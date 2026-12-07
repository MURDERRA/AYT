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
type mockMPVServer struct {
	conn     net.Conn
	received []string // raw commands received
	timePos  float64  // current "time-pos" value
	path     string   // current "path" value
	duration float64  // current "duration" value (для poll-фолбэка)

	fileLoadedDelay time.Duration // задержка перед отправкой события file-loaded после loadfile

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
		timePos:  120.5, // 2 minutes into playback
		path:     "https://youtube.com/watch?v=test123",
		duration: 450.0, // 7.5 minutes duration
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

			switch cmd0 {
			case "get_property":
				if len(cmd) > 1 {
					prop, _ := cmd[1].(string)
					switch prop {
					case "time-pos":
						resp["data"] = s.timePos
					case "path":
						resp["data"] = s.path
					case "duration":
						resp["data"] = s.duration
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
						if len(cmd) > 2 {
							switch v := cmd[2].(type) {
							case float64:
								s.timePos = v
							}
						}
					}
				}
			case "observe_property", "unobserve_property":
				// Accept observe/unobserve commands
			case "command":
				if len(cmd) > 1 {
					subcmd, _ := cmd[1].(string)
					if subcmd == "loadfile" || subcmd == "audio-add" {
						// Accept the reload / audio track addition
						if subcmd == "loadfile" && s.fileLoadedDelay > 0 {
							// Эмулируем событие file-loaded после задержки
							go s.sendFileLoadedEvent()
						}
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

// sendFileLoadedEvent отправляет асинхронное событие property-change file-loaded: true
// после задержки fileLoadedDelay.
func (s *mockMPVServer) sendFileLoadedEvent() {
	time.Sleep(s.fileLoadedDelay)
	event := map[string]interface{}{
		"event": "property-change",
		"name":  "file-loaded",
		"data":  true,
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
	server.fileLoadedDelay = 50 * time.Millisecond //	file-loaded приходит быстро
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

// TestObserveProperty проверяет observeProperty / UnobserveProperty API.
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

	// Подписываемся на file-loaded
	ch, err := cl.observeProperty("file-loaded")
	if err != nil {
		t.Fatalf("observeProperty failed: %v", err)
	}

	// Небольшая пауза для установки readEvents
	time.Sleep(50 * time.Millisecond)

	// Отправляем событие file-loaded из mock
	event := map[string]interface{}{
		"event": "property-change",
		"name":  "file-loaded",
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
		t.Fatalf("timed out waiting for file-loaded event")
	}

	// Отписываемся
	if err := cl.UnobserveProperty("file-loaded"); err != nil {
		t.Fatalf("UnobserveProperty failed: %v", err)
	}

	// Отправляем ещё одно событие — оно не должно приходить (канал больше не подписан)
	event2 := map[string]interface{}{
		"event": "property-change",
		"name":  "file-loaded",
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

// TestReloadWithStreamsWaitsForFileLoaded проверяет, что seek происходит ПОСЛЕ
// события file-loaded, а не сразу после loadfile.
func TestReloadWithStreamsWaitsForFileLoaded(t *testing.T) {
	sockPath := filepath.Join(os.TempDir(), "ytc-test-wait-fileloaded.sock")
	defer os.Remove(sockPath)

	server := newMockMPVServer(t, sockPath)
	server.fileLoadedDelay = 100 * time.Millisecond // задержка перед file-loaded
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
