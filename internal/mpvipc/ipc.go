// Package mpvipc provides a minimal mpv JSON IPC client.
// mpv docs: https://mpv.io/manual/stable/#json-ipc
package mpvipc

import (
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Client — клиент к mpv IPC unix-сокету.
type Client struct {
	mu    sync.Mutex
	conn  net.Conn
	reqID atomic.Int64
}

// Open подключается к unix-сокету.
// mpv создаёт сокет при старте с флагом --input-ipc-server=PATH.
func Open(sockPath string) (*Client, error) {
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("mpv ipc: %w", err)
	}
	return &Client{conn: conn}, nil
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

	buf := make([]byte, 8192)
	for {
		n, err := c.conn.Read(buf)
		if err != nil {
			return nil, fmt.Errorf("ipc read: %w", err)
		}
		var resp ipcResponse
		if json.Unmarshal(buf[:n], &resp) != nil {
			continue // событие, не ответ — пропускаем
		}
		if resp.RequestID != id {
			continue
		}
		if resp.Error != "" && resp.Error != "success" {
			return nil, fmt.Errorf("mpv: %s", resp.Error)
		}
		return resp.Data, nil
	}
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

// IsAlive проверяет жив ли mpv.
func (c *Client) IsAlive() bool {
	_, err := c.GetProperty("pid")
	return err == nil
}

// SetQualityAndReload устанавливает ytdl-format и перезагружает текущее видео.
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
