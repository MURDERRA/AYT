// Package mpvipc provides a minimal mpv JSON IPC client.
// mpv docs: https://mpv.io/manual/stable/#json-ipc
package mpvipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Client — клиент к mpv IPC unix-сокету.
type Client struct {
	mu      sync.Mutex
	conn    net.Conn
	scanner *bufio.Scanner // персистентный сканер — важно для корректного чтения
	reqID   atomic.Int64
}

// Open подключается к unix-сокету.
// mpv создаёт сокет при старте с флагом --input-ipc-server=PATH.
func Open(sockPath string) (*Client, error) {
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("mpv ipc: %w", err)
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 64*1024)
	return &Client{conn: conn, scanner: scanner}, nil
}

// TryOpen пробует подключиться, возвращает nil при ошибке.
func TryOpen(sockPath string) *Client {
	cl, _ := Open(sockPath)
	return cl
}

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

// command отправляет команду и читает ответ построчно.
// mpv пишет один JSON-объект на строку; между нашим ответом могут быть event-строки.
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

	// Читаем строки пока не найдём ответ с нашим request_id.
	// scanner.Scan() буферизует данные между вызовами — это ключевое.
	for c.scanner.Scan() {
		c.conn.SetDeadline(time.Now().Add(5 * time.Second))
		var resp ipcResponse
		if err := json.Unmarshal(c.scanner.Bytes(), &resp); err != nil {
			continue // event без request_id или некорректный JSON
		}
		if resp.RequestID != id {
			continue // event или ответ на другой запрос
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

// GetProperty возвращает значение свойства mpv.
func (c *Client) GetProperty(name string) (interface{}, error) {
	return c.command("get_property", name)
}

// SetProperty устанавливает свойство mpv.
func (c *Client) SetProperty(name string, value interface{}) error {
	_, err := c.command("set_property", name, value)
	return err
}

// GetString возвращает строковое свойство.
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

// GetFloat64 возвращает числовое свойство mpv.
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

// GetBool возвращает булевое свойство mpv.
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

// IsAlive проверяет жив ли mpv через ping (get_property pid).
func (c *Client) IsAlive() bool {
	_, err := c.GetProperty("pid")
	return err == nil
}

// TogglePause переключает паузу.
func (c *Client) TogglePause() error {
	_, err := c.command("cycle", "pause")
	return err
}

// Quit отправляет команду выхода mpv.
func (c *Client) Quit() {
	c.command("quit") //nolint
}

// SetQualityAndReload устанавливает ytdl-format и перезагружает текущий файл.
func (c *Client) SetQualityAndReload(ytdlFormat string) error {
	if err := c.SetProperty("ytdl-format", ytdlFormat); err != nil {
		return err
	}
	path, err := c.GetString("path")
	if err != nil {
		return err
	}
	_, err = c.command("loadfile", path, "replace")
	return err
}
