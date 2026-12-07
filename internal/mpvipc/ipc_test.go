package mpvipc

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// mockMPVServer implements a minimal mpv IPC test server.
// It handles the JSON IPC protocol used by ReloadWithStreams.
// Повторяет реальное поведение mpv: file-loaded — это событие (event),
// set_property time-pos до готовности файла отвечает "property unavailable".
type mockMPVServer struct {
	conn     net.Conn
	received []string // raw commands received
	timePos  float64  // current "time-pos" value
	path     string   // current "path" value
	duration float64  // current "duration" value (для poll-фолбэка)

	fileLoadedDelay time.Duration // задержка до готовности нового файла после loadfile
	sendFileEvent   bool          // слать ли событие {"event":"file-loaded"} по готовности

	fileReady bool // новый файл готов к seek (длительность/time-pos доступны)

	stateMu  sync.Mutex // защита fileReady/timePos между горутинами mock
	once     sync.Once
	writer   *bufio.Writer // для отправки событий из горутин
	writerMu sync.Mutex    // защита записи в writer
}

func newMockMPVServer(t *testing.T, sockPath string) *mockMPVServer {
	// Clean up any leftover socket
	_ = os.Remove(sockPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("failed to listen on unix socket: %v", err)
	}

	s := &mockMPVServer{
		timePos:   120.5, // 2 minutes into playback
		path:      "https://youtube.com/watch?v=test123",
		duration:  450.0, // 7.5 minutes duration
		fileReady: true,  // файл уже загружен до первого loadfile
	}

	go func() {
		defer ln.Close()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		s.conn = conn
		defer conn.Close()
		scanner := bufio.NewScanner(conn)
		scanner.Buffer(make([]byte, 64*1024), 64*1024)

		writer := bufio.NewWriter(conn)
		s.writer = writer
		defer writer.Flush()

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			s.received = append(s.received, line)

			var req struct {
				Command   []interface{} `json:"command"`
				RequestID int64         `json:"request_id"`
			}
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				continue
			}

			resp := map[string]interface{}{
				"request_id": req.RequestID,
				"error":      "success",
			}

			cmd := req.Command
			if len(cmd) == 0 {
				continue
			}

			cmd0, _ := cmd[0].(string)

			s.stateMu.Lock()
			fileReady := s.fileReady
			timePosVal := s.timePos
			pathVal := s.path
			durationVal := s.duration
			s.stateMu.Unlock()

			switch cmd0 {
			case "get_property":
				if len(cmd) > 1 {
					prop, _ := cmd[1].(string)
					switch prop {
					case "time-pos":
						resp["data"] = timePosVal
					case "path":
						resp["data"] = pathVal
					case "duration":
						if fileReady {
							resp["data"] = durationVal
						} else {
							resp["error"] = "property unavailable"
						}
					case "pid":
						resp["data"] = float64(12345)
					default:
						resp["data"] = nil
					}
				}
			case "set_property":
				if len(cmd) > 1 {
					prop, _ := cmd[1].(string)
					if prop == "time-pos" {
						// Реальный mpv: пока новый файл не загружен, time-pos недоступен.
						if !fileReady {
							resp["error"] = "property unavailable"
						} else if len(cmd) > 2 {
							if v, ok := cmd[2].(float64); ok {
								s.stateMu.Lock()
								s.timePos = v
								s.stateMu.Unlock()
							}
						}
					}
				}
			case "observe_property":
				// Реальный контракт mpv: ["observe_property", <id>, "<name>"].
				if len(cmd) != 3 {
					resp["error"] = "invalid parameter"
				} else if _, ok := cmd[1].(float64); !ok {
					resp["error"] = "invalid parameter"
				}
			case "unobserve_property":
				// Реальный контракт mpv: ["unobserve_property", <id>].
				if len(cmd) != 2 {
					resp["error"] = "invalid parameter"
				} else if _, ok := cmd[1].(float64); !ok {
					resp["error"] = "invalid parameter"
				}
			case "loadfile":
				// Новый файл: time-pos/duration недоступны до готовности.
				s.stateMu.Lock()
				s.fileReady = false
				s.timePos = 0
				delay := s.fileLoadedDelay
				sendEvent := s.sendFileEvent
				s.stateMu.Unlock()
				if sendEvent {
					// Готовность наступит через delay; событие file-loaded шлём по готовности.
					go s.finishFileLoad(delay)
				} else {
					// Файл готов сразу (фолбэк-тест без события).
					s.stateMu.Lock()
					s.fileReady = true
					s.stateMu.Unlock()
				}
			case "audio-add":
				// Accept audio track addition.
			case "command":
				if len(cmd) > 1 {
					subcmd, _ := cmd[1].(string)
					if subcmd == "loadfile" || subcmd == "audio-add" {
						// Accept the reload / audio track addition
					}
				}
			case "quit":
				return
			}

			data, _ := json.Marshal(resp)
			data = append(data, '\n')
			writer.Write(data)
			writer.Flush()
		}
	}()

	return s
}

// finishFileLoad помечает файл готовым через delay и шлёт асинхронное
// событие {"event":"file-loaded"} — так же, как реальный mpv (MPV_EVENT_FILE_LOADED).
func (s *mockMPVServer) finishFileLoad(delay time.Duration) {
	time.Sleep(delay)

	s.stateMu.Lock()
	s.fileReady = true
	s.stateMu.Unlock()

	event := map[string]interface{}{
		"event": "file-loaded",
	}
	data, _ := json.Marshal(event)
	data = append(data, '\n')

	s.writerMu.Lock()
	defer s.writerMu.Unlock()
	s.writer.Write(data)
	s.writer.Flush()
}

func (s *mockMPVServer) close() {
	s.once.Do(func() {
		if s.conn != nil {
			s.conn.Close()
		}
	})
}

func TestReloadWithStreamsPreservesTimePos(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-mpv.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	server.fileLoadedDelay = 50 * time.Millisecond // файл готов через 50мс
	server.sendFileEvent = true                    // шлём событие {"event":"file-loaded"}
	defer server.close()

	cl, err := Open(sockPath)
	if err != nil {
		t.Fatalf("failed to open IPC client: %v", err)
	}
	defer cl.Close()

	// Capture time-pos before
	before, _ := cl.GetFloat64("time-pos")
	if before != 120.5 {
		t.Fatalf("expected initial time-pos=120.5, got %v", before)
	}

	// Change quality — this should save time-pos, loadfile new streams, and restore time-pos
	newVideoURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=398"
	newAudioURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=140"
	err = cl.ReloadWithStreams(newVideoURL, newAudioURL)
	if err != nil {
		t.Fatalf("ReloadWithStreams failed: %v", err)
	}

	// Verify commands were sent in correct order
	received := strings.Join(server.received, "|")
	if !strings.Contains(received, `"get_property","time-pos"`) {
		t.Fatalf("expected get_property time-pos to be called first, got: %s", received)
	}
	if !strings.Contains(received, `"loadfile"`) {
		t.Fatalf("expected loadfile command, got: %s", received)
	}
	if !strings.Contains(received, `"audio-add"`) {
		t.Fatalf("expected audio-add command, got: %s", received)
	}
	if !strings.Contains(received, `"set_property","time-pos"`) {
		t.Fatalf("expected set_property time-pos to restore position, got: %s", received)
	}

	// Verify time-pos was restored after reload
	after, _ := cl.GetFloat64("time-pos")
	if after != 120.5 {
		t.Fatalf("expected time-pos restored to 120.5, got %v", after)
	}
}

func TestReloadWithStreamsWithZeroTimePos(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-mpv2.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	server.timePos = 0 // no playback position yet
	defer server.close()

	cl, err := Open(sockPath)
	if err != nil {
		t.Fatalf("failed to open IPC client: %v", err)
	}
	defer cl.Close()

	newVideoURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=398"
	newAudioURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=140"
	err = cl.ReloadWithStreams(newVideoURL, newAudioURL)
	if err != nil {
		t.Fatalf("ReloadWithStreams failed: %v", err)
	}

	received := strings.Join(server.received, "|")
	// When time-pos is 0, it should NOT try to restore it
	if strings.Contains(received, `"set_property","time-pos"`) {
		t.Fatalf("expected NO time-pos restore when initial position is 0, got: %s", received)
	}
	// But loadfile and audio-add should still be called
	if !strings.Contains(received, `"loadfile"`) {
		t.Fatalf("expected loadfile command, got: %s", received)
	}
	if !strings.Contains(received, `"audio-add"`) {
		t.Fatalf("expected audio-add command, got: %s", received)
	}
}

// TestObserveProperty проверяет observeProperty / UnobserveProperty API
// (контракт mpv: ["observe_property", <id>, "<name>"]).
func TestObserveProperty(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-observe.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	defer server.close()

	cl, err := Open(sockPath)
	if err != nil {
		t.Fatalf("failed to open IPC client: %v", err)
	}
	defer cl.Close()

	// Подписываемся на реальное свойство (file-loaded — событие, не property)
	ch, err := cl.observeProperty("pause")
	if err != nil {
		t.Fatalf("observeProperty failed: %v", err)
	}

	// Проверяем, что observe_property ушёл с numeric id (контракт mpv)
	observed := false
	for _, line := range server.received {
		if strings.Contains(line, `"observe_property"`) {
			observed = true
			var req struct {
				Command []interface{} `json:"command"`
			}
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				t.Fatalf("bad observe_property request: %s", line)
			}
			if len(req.Command) != 3 {
				t.Fatalf("observe_property must have [cmd, id, name], got: %s", line)
			}
			if _, ok := req.Command[1].(float64); !ok {
				t.Fatalf("observe_property id must be numeric, got: %s", line)
			}
		}
	}
	if !observed {
		t.Fatalf("observe_property command not sent, got: %v", server.received)
	}

	// Небольшая пауза для установки readEvents
	time.Sleep(50 * time.Millisecond)

	// Отправляем событие property-change из mock
	event := map[string]interface{}{
		"event": "property-change",
		"name":  "pause",
		"data":  true,
	}
	eventData, _ := json.Marshal(event)
	eventData = append(eventData, '\n')

	server.writerMu.Lock()
	server.writer.Write(eventData)
	server.writer.Flush()
	server.writerMu.Unlock()

	// Проверяем, что событие пришло в канал
	select {
	case data := <-ch:
		if loaded, ok := data.(bool); !ok || !loaded {
			t.Fatalf("expected true, got %v (%T)", data, data)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for pause property-change event")
	}

	// Отписываемся
	if err := cl.UnobserveProperty("pause"); err != nil {
		t.Fatalf("UnobserveProperty failed: %v", err)
	}

	// Проверяем, что unobserve_property ушёл только с id (без имени)
	unobserved := false
	for _, line := range server.received {
		if strings.Contains(line, `"unobserve_property"`) {
			unobserved = true
			var req struct {
				Command []interface{} `json:"command"`
			}
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				t.Fatalf("bad unobserve_property request: %s", line)
			}
			if len(req.Command) != 2 {
				t.Fatalf("unobserve_property must have [cmd, id], got: %s", line)
			}
		}
	}
	if !unobserved {
		t.Fatalf("unobserve_property command not sent, got: %v", server.received)
	}

	// Отправляем ещё одно событие — оно не должно приходить (канал больше не подписан)
	event2 := map[string]interface{}{
		"event": "property-change",
		"name":  "pause",
		"data":  false,
	}
	eventData2, _ := json.Marshal(event2)
	eventData2 = append(eventData2, '\n')

	server.writerMu.Lock()
	server.writer.Write(eventData2)
	server.writer.Flush()
	server.writerMu.Unlock()

	select {
	case data := <-ch:
		t.Fatalf("expected no events after unsubscribe, got %v", data)
	case <-time.After(200 * time.Millisecond):
		// Ожидаемо: событие не пришло
	}
}

// TestObservePropertyRejectsMalformedCommands проверяет, что mock (контракт mpv)
// отклоняет observe/unobserve без numeric id — защита от регрессии.
func TestObservePropertyRejectsMalformedCommands(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-observe-bad.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	defer server.close()

	cl, err := Open(sockPath)
	if err != nil {
		t.Fatalf("failed to open IPC client: %v", err)
	}
	defer cl.Close()

	// Старый сломанный формат: ["observe_property", name] — без id
	if _, err := cl.command("observe_property", "pause"); err == nil {
		t.Fatalf("expected error for observe_property without numeric id")
	}
	// Старый сломанный формат unobserve: ["unobserve_property", name]
	if _, err := cl.command("unobserve_property", "pause"); err == nil {
		t.Fatalf("expected error for unobserve_property without numeric id")
	}
}

// TestReloadWithStreamsWaitsForFileLoaded проверяет, что seek происходит ПОСЛЕ
// события file-loaded, а не сразу после loadfile.
func TestReloadWithStreamsWaitsForFileLoaded(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-wait-fileloaded.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	server.fileLoadedDelay = 100 * time.Millisecond // задержка перед file-loaded
	server.sendFileEvent = true                     // шлём событие {"event":"file-loaded"}
	defer server.close()

	cl, err := Open(sockPath)
	if err != nil {
		t.Fatalf("failed to open IPC client: %v", err)
	}
	defer cl.Close()

	timePos, _ := cl.GetFloat64("time-pos")
	if timePos != 120.5 {
		t.Fatalf("expected initial time-pos=120.5, got %v", timePos)
	}

	newVideoURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=398"
	newAudioURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=140"
	err = cl.ReloadWithStreams(newVideoURL, newAudioURL)
	if err != nil {
		t.Fatalf("ReloadWithStreams failed: %v", err)
	}

	received := strings.Join(server.received, "|")

	// Проверяем порядок: loadfile ДО set_property time-pos
	loadfileIdx := strings.Index(received, `"loadfile"`)
	setPropIdx := strings.Index(received, `"set_property","time-pos"`)
	if loadfileIdx < 0 {
		t.Fatalf("expected loadfile command, got: %s", received)
	}
	if setPropIdx < 0 {
		t.Fatalf("expected set_property time-pos command, got: %s", received)
	}
	if loadfileIdx > setPropIdx {
		t.Fatalf("expected loadfile BEFORE set_property time-pos, got: %s", received)
	}

	// Проверяем, что time-pos восстановлен
	after, _ := cl.GetFloat64("time-pos")
	if after != 120.5 {
		t.Fatalf("expected time-pos restored to 120.5, got %v", after)
	}
}

// TestReloadWithStreamsFallbackOnTimeout проверяет фолбэк на poll duration,
// когда событие file-loaded НЕ приходит.
func TestReloadWithStreamsFallbackOnTimeout(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-fallback.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	server.fileLoadedDelay = 0 // событие file-loaded НЕ приходит
	server.duration = 450.0    // duration доступен для poll-фолбэка
	defer server.close()

	cl, err := Open(sockPath)
	if err != nil {
		t.Fatalf("failed to open IPC client: %v", err)
	}
	defer cl.Close()

	timePos, _ := cl.GetFloat64("time-pos")
	if timePos != 120.5 {
		t.Fatalf("expected initial time-pos=120.5, got %v", timePos)
	}

	newVideoURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=398"
	newAudioURL := "https://rr1---sn-test.googlevideo.com/videoplayback?itag=140"
	err = cl.ReloadWithStreams(newVideoURL, newAudioURL)
	if err != nil {
		t.Fatalf("ReloadWithStreams failed: %v", err)
	}

	received := strings.Join(server.received, "|")

	// Проверяем, что set_property time-pos был вызван (через фолбэк)
	if !strings.Contains(received, `"set_property","time-pos"`) {
		t.Fatalf("expected set_property time-pos via fallback, got: %s", received)
	}

	// Проверяем, что duration был опрошен (фолбэк сработал)
	if !strings.Contains(received, `"get_property","duration"`) {
		t.Fatalf("expected get_property duration for fallback poll, got: %s", received)
	}

	// Проверяем, что time-pos восстановлен
	after, _ := cl.GetFloat64("time-pos")
	if after != 120.5 {
		t.Fatalf("expected time-pos restored to 120.5 via fallback, got %v", after)
	}
}
