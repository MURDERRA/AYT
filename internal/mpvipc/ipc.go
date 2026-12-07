// Package mpvipc provides a minimal JSON IPC client for mpv.
// Protocol: https://mpv.io/manual/stable/#json-ipc
package mpvipc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Client is an mpv IPC unix-socket client.
type Client struct {
	mu      sync.Mutex
	conn    net.Conn
	scanner *bufio.Scanner
	reqID   atomic.Int64

	eventMu       sync.Mutex
	eventHandlers map[string][]chan interface{} // имя свойства/события -> список каналов для диспатча
	observeIDs    map[string]int64              // имя свойства -> id подписки (observe_property id)
	eventWg       sync.WaitGroup                // для graceful shutdown горутины readEvents
	eventStop     chan struct{}                 // сигнал остановки readEvents

	pendingMu        sync.Mutex
	pendingResponses map[int64]chan ipcResponse // request_id -> канал для ответа на команду
}

// Open connects to the mpv IPC socket created with --input-ipc-server=PATH.
// Запускает горутину readEvents для приёма и диспатча асинхронных событий mpv.
func Open(sockPath string) (*Client, error) {
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("mpv ipc: %w", err)
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)
	c := &Client{
		conn:             conn,
		scanner:          scanner,
		eventHandlers:    make(map[string][]chan interface{}),
		observeIDs:       make(map[string]int64),
		eventStop:        make(chan struct{}),
		pendingResponses: make(map[int64]chan ipcResponse),
	}
	c.eventWg.Add(1)
	go c.readEvents()
	return c, nil
}

// TryOpen connects to the socket, returning nil on failure.
func TryOpen(sockPath string) *Client {
	cl, _ := Open(sockPath)
	return cl
}

// Close closes the connection.
// Останавливает горутину readEvents перед закрытием соединения.
func (c *Client) Close() {
	if c.conn != nil {
		close(c.eventStop)
		// Сбрасываем дедлайн чтения, чтобы разблокировать scanner.Scan() в readEvents()
		_ = c.conn.SetReadDeadline(time.Now())
		c.eventWg.Wait()
		c.conn.Close()
	}
}

// readEvents читает строки из IPC-сокета и диспатчит асинхронные события mpv.
// Строки с request_id (ответы на command()) пропускаются — они обрабатываются в command().
// События (без request_id, с полем "event") диспатчатся в зарегистрированные каналы.
func (c *Client) readEvents() {
	defer c.eventWg.Done()

	for {
		select {
		case <-c.eventStop:
			return
		default:
		}

		if !c.scanner.Scan() {
			return
		}

		line := string(bytes.TrimSpace(c.scanner.Bytes()))
		if line == "" {
			continue
		}

		var raw map[string]interface{}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}

		// Если есть request_id — это ответ на команду, отправляем в pending channel
		if reqID, ok := raw["request_id"].(float64); ok {
			c.pendingMu.Lock()
			ch, exists := c.pendingResponses[int64(reqID)]
			if exists {
				delete(c.pendingResponses, int64(reqID))
			}
			c.pendingMu.Unlock()

			if exists {
				var resp ipcResponse
				if err := json.Unmarshal([]byte(line), &resp); err == nil {
					select {
					case ch <- resp:
					default:
						// Канал полон или уже не ждёт — игнорируем
					}
				}
			}
			continue
		}

		// Если есть поле event — это асинхронное событие mpv.
		eventName, _ := raw["event"].(string)
		if eventName == "" {
			continue
		}

		data := raw["data"]

		// Для property-change событий используем имя свойства из поля "name"
		// (например, {"event":"property-change","name":"time-pos","data":12.5}
		//  должен диспатчиться под ключом "time-pos").
		// Прочие события ({"event":"file-loaded"}) диспатчатся под своим именем.
		dispatchName := eventName
		if eventName == "property-change" {
			if propName, ok := raw["name"].(string); ok {
				dispatchName = propName
			}
		}

		c.dispatchEvent(dispatchName, data)
	}
}

// dispatchEvent отправляет данные в все зарегистрированные каналы для данного свойства.
// Отправка неблокирующая — если канал переполнен, событие пропускается.
func (c *Client) dispatchEvent(name string, data interface{}) {
	c.eventMu.Lock()
	channels := c.eventHandlers[name]
	c.eventMu.Unlock()

	for _, ch := range channels {
		select {
		case ch <- data:
		default:
			// Канал полон — пропускаем событие, не блокируем readEvents.
		}
	}
}

type ipcRequest struct {
	Command   []interface{} `json:"command"`
	RequestID int64         `json:"request_id"`
}

type ipcResponse struct {
	Data      interface{} `json:"data"`
	Error     string      `json:"error"`
	RequestID int64       `json:"request_id"`
}

// command sends a JSON command and waits for the matching response.
// Ответ приходит через pendingResponses канал, который заполняет readEvents().
func (c *Client) command(args ...interface{}) (interface{}, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	id := c.reqID.Add(1)
	data, _ := json.Marshal(ipcRequest{Command: args, RequestID: id})
	data = append(data, '\n')

	respCh := make(chan ipcResponse, 1)

	c.pendingMu.Lock()
	c.pendingResponses[id] = respCh
	c.pendingMu.Unlock()

	// Удаляем pending запись при выходе, чтобы не течь памятью
	defer func() {
		c.pendingMu.Lock()
		delete(c.pendingResponses, id)
		c.pendingMu.Unlock()
	}()

	c.conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.conn.Write(data); err != nil {
		return nil, fmt.Errorf("ipc write: %w", err)
	}

	select {
	case resp := <-respCh:
		if resp.Error != "" && resp.Error != "success" {
			return nil, fmt.Errorf("mpv: %s", resp.Error)
		}
		return resp.Data, nil
	case <-time.After(5 * time.Second):
		return nil, fmt.Errorf("ipc: timeout waiting for response")
	}
}

// GetProperty returns the value of an mpv property.
func (c *Client) GetProperty(name string) (interface{}, error) {
	return c.command("get_property", name)
}

// SetProperty sets an mpv property.
func (c *Client) SetProperty(name string, value interface{}) error {
	_, err := c.command("set_property", name, value)
	return err
}

// GetString returns a string mpv property.
func (c *Client) GetString(name string) (string, error) {
	v, err := c.GetProperty(name)
	if err != nil {
		return "", err
	}
	if s, ok := v.(string); ok {
		return s, nil
	}
	return fmt.Sprintf("%v", v), nil
}

// GetFloat64 returns a numeric mpv property.
func (c *Client) GetFloat64(name string) (float64, error) {
	v, err := c.GetProperty(name)
	if err != nil {
		return 0, err
	}
	switch val := v.(type) {
	case float64:
		return val, nil
	case int:
		return float64(val), nil
	}
	return 0, fmt.Errorf("unexpected type %T for %s", v, name)
}

// GetBool returns a boolean mpv property.
func (c *Client) GetBool(name string) (bool, error) {
	v, err := c.GetProperty(name)
	if err != nil {
		return false, err
	}
	if b, ok := v.(bool); ok {
		return b, nil
	}
	return false, nil
}

// IsAlive checks whether mpv is still running.
func (c *Client) IsAlive() bool {
	_, err := c.GetProperty("pid")
	return err == nil
}

// TogglePause toggles playback pause.
func (c *Client) TogglePause() error {
	_, err := c.command("cycle", "pause")
	return err
}

// Quit sends the quit command to mpv.
func (c *Client) Quit() {
	c.command("quit") //nolint
}

// observeProperty подписывается на изменения свойства в mpv через observe_property.
// Контракт mpv: ["observe_property", <id>, "<name>"], далее приходят события
// {"event":"property-change","id":<id>,"name":"<name>","data":...}.
// Создаёт канал с буфером 16 и регистрирует его в eventHandlers[name].
// Возвращает канал для получения событий property-change.
func (c *Client) observeProperty(name string) (chan interface{}, error) {
	ch := make(chan interface{}, 16)
	id := c.reqID.Add(1)

	c.eventMu.Lock()
	c.eventHandlers[name] = append(c.eventHandlers[name], ch)
	c.observeIDs[name] = id
	c.eventMu.Unlock()

	if _, err := c.command("observe_property", id, name); err != nil {
		c.eventMu.Lock()
		c.eventHandlers[name] = removeChannel(c.eventHandlers[name], ch)
		delete(c.observeIDs, name)
		c.eventMu.Unlock()
		return nil, fmt.Errorf("observe_property %s: %w", name, err)
	}
	return ch, nil
}

// UnobserveProperty отписывается от свойства через unobserve_property
// (контракт mpv: ["unobserve_property", <id>] — только id, без имени)
// и удаляет все зарегистрированные каналы для этого имени.
func (c *Client) UnobserveProperty(name string) error {
	c.eventMu.Lock()
	delete(c.eventHandlers, name)
	id, ok := c.observeIDs[name]
	delete(c.observeIDs, name)
	c.eventMu.Unlock()

	if !ok {
		return nil
	}
	_, err := c.command("unobserve_property", id)
	return err
}

// subscribeEvent регистрирует канал для приёма асинхронных событий mpv
// (например, {"event":"file-loaded"}). События приходят автоматически —
// команда подписки не нужна. Возвращает канал и функцию отписки.
func (c *Client) subscribeEvent(name string) (chan interface{}, func()) {
	ch := make(chan interface{}, 16)

	c.eventMu.Lock()
	c.eventHandlers[name] = append(c.eventHandlers[name], ch)
	c.eventMu.Unlock()

	unsub := func() {
		c.eventMu.Lock()
		c.eventHandlers[name] = removeChannel(c.eventHandlers[name], ch)
		c.eventMu.Unlock()
	}
	return ch, unsub
}

// WaitForProperty блокирует до получения события property-change для name
// или истечения таймаута. При ошибке подписки возвращает ошибку сразу.
func (c *Client) WaitForProperty(name string, timeout time.Duration) (interface{}, error) {
	ch, err := c.observeProperty(name)
	if err != nil {
		return nil, err
	}
	defer c.UnobserveProperty(name)

	select {
	case data := <-ch:
		return data, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("timeout waiting for property %s", name)
	}
}

// removeChannel удаляет канал из списка каналов свойства.
func removeChannel(chans []chan interface{}, ch chan interface{}) []chan interface{} {
	for i, c := range chans {
		if c == ch {
			return append(chans[:i], chans[i+1:]...)
		}
	}
	return chans
}

// ReloadWithStreams перезагружает воспроизведение с новыми прямыми stream URL,
// сохраняя позицию (time-pos). Это реальная смена качества: ytc резолвит
// новые URL через yt-dlp с нужным форматом и передаёт их сюда.
// videoURL — новый прямой видео URL, audioURL — новый прямой аудио URL (может быть "").
func (c *Client) ReloadWithStreams(videoURL, audioURL string) error {
	// Save current playback position before reloading.
	timePos, err := c.GetFloat64("time-pos")
	if err != nil {
		// "property unavailable" — mpv не готов или позиция недоступна, используем 0
		if strings.Contains(err.Error(), "property unavailable") {
			fmt.Fprintf(os.Stderr, "ytc: time-pos unavailable, using 0: %v\n", err)
			timePos = 0
		} else {
			return err
		}
	}

	// Подписываемся на событие file-loaded ДО loadfile, чтобы не пропустить его.
	// file-loaded — это event mpv (MPV_EVENT_FILE_LOADED), а не observable property:
	// JSON IPC шлёт {"event":"file-loaded"} автоматически, команда подписки не нужна.
	fileLoadedCh, unsubFileLoaded := c.subscribeEvent("file-loaded")
	defer unsubFileLoaded()

	// Reload video with new direct URL.
	if _, err := c.command("loadfile", videoURL, "replace"); err != nil {
		return fmt.Errorf("loadfile video: %w", err)
	}

	// Add new audio track if provided (external audio from yt-dlp DASH).
	// Non-fatal: mpv may already have an audio track from --audio-file at startup.
	if audioURL != "" {
		if _, err := c.command("audio-add", audioURL, "auto"); err != nil {
			fmt.Fprintf(os.Stderr, "ytc: audio-add failed (non-fatal, keeping existing audio): %v\n", err)
		}
	}

	// Restore playback position if we had one.
	if timePos > 0 {
		// Ждём событие file-loaded (3с таймаут), затем poll duration и seek.
		if err := c.waitForFileLoadedAndSeek(fileLoadedCh, timePos); err != nil {
			// Non-fatal: position restore failed, video will play from start
			fmt.Fprintf(os.Stderr, "ytc: time-pos restore failed (non-fatal): %v\n", err)
		}
	}

	return nil
}

// waitForFileLoadedAndSeek ждёт событие file-loaded (таймаут 3с), затем
// poll duration > 0 (макс. 1с) и вызывает SetProperty("time-pos", pos).
// Если событие не пришло — фолбэк: poll duration 20×100мс (макс. 2с).
// Сырое событие {"event":"file-loaded"} приходит с data == nil.
func (c *Client) waitForFileLoadedAndSeek(ch chan interface{}, timePos float64) error {
	// Phase 1: Ждём событие file-loaded в течение 3 секунд.
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()

	timedOut := false
	for !timedOut {
		select {
		case data := <-ch:
			// data == nil — сырое событие file-loaded; bool — property-change.
			loaded, ok := data.(bool)
			if data == nil || (ok && loaded) {
				// Событие file-loaded получено, но файл может быть ещё не готов к seek.
				// Дополнительно ждём duration > 0 (макс. 1с).
				for i := 0; i < 10; i++ {
					dur, _ := c.GetFloat64("duration")
					if dur > 0 {
						fmt.Fprintf(os.Stderr, "ytc: file-loaded, duration=%v, seeking to %v\n", dur, timePos)
						return c.SetProperty("time-pos", timePos)
					}
					time.Sleep(100 * time.Millisecond)
				}
				fmt.Fprintf(os.Stderr, "ytc: file-loaded, duration still 0, seeking anyway to %v\n", timePos)
				return c.SetProperty("time-pos", timePos)
			}
			// file-loaded: false — продолжаем ждать
		case <-timer.C:
			timedOut = true
		}
	}

	// Phase 2: Фолбэк — poll duration (макс. 2 секунд).
	fmt.Fprintf(os.Stderr, "ytc: file-loaded timeout, fallback poll duration\n")
	for i := 0; i < 20; i++ {
		dur, _ := c.GetFloat64("duration")
		if dur > 0 {
			fmt.Fprintf(os.Stderr, "ytc: fallback duration=%v, seeking to %v\n", dur, timePos)
			return c.SetProperty("time-pos", timePos)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timeout waiting for new file to load")
}
