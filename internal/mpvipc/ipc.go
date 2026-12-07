// Package mpvipc provides a minimal JSON IPC client for mpv.
// Protocol: https://mpv.io/manual/stable/#json-ipc
package mpvipc

import (
	"bufio"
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
}

// Open connects to the mpv IPC socket created with --input-ipc-server=PATH.
func Open(sockPath string) (*Client, error) {
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("mpv ipc: %w", err)
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)
	return &Client{conn: conn, scanner: scanner}, nil
}

// TryOpen connects to the socket, returning nil on failure.
func TryOpen(sockPath string) *Client {
	cl, _ := Open(sockPath)
	return cl
}

// Close closes the connection.
func (c *Client) Close() {
	if c.conn != nil {
		c.conn.Close()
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

// command sends a JSON command and reads the matching response line.
// mpv writes one JSON object per line; unrelated events are skipped.
func (c *Client) command(args ...interface{}) (interface{}, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	id := c.reqID.Add(1)
	data, _ := json.Marshal(ipcRequest{Command: args, RequestID: id})
	data = append(data, '\n')

	c.conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.conn.Write(data); err != nil {
		return nil, fmt.Errorf("ipc write: %w", err)
	}

	for c.scanner.Scan() {
		c.conn.SetDeadline(time.Now().Add(5 * time.Second))
		var resp ipcResponse
		if json.Unmarshal(c.scanner.Bytes(), &resp) != nil {
			continue
		}
		if resp.RequestID != id {
			continue
		}
		if resp.Error != "" && resp.Error != "success" {
			return nil, fmt.Errorf("mpv: %s", resp.Error)
		}
		return resp.Data, nil
	}
	if err := c.scanner.Err(); err != nil {
		return nil, fmt.Errorf("ipc scan: %w", err)
	}
	return nil, fmt.Errorf("ipc: connection closed")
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
	// Wait briefly for the new file to start loading before seeking.
	if timePos > 0 {
		// Small delay to let mpv begin loading the new stream
		time.Sleep(300 * time.Millisecond)
		if err := c.SetProperty("time-pos", timePos); err != nil {
			// Non-fatal: position restore failed, video will play from start
			fmt.Fprintf(os.Stderr, "ytc: time-pos restore failed (non-fatal): %v\n", err)
		}
	}

	return nil
}
