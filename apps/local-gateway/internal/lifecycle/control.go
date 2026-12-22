// Package lifecycle exposes process management only over a user-private Unix
// socket. It never trusts a PID file or kills an arbitrary port owner.
package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type Status struct {
	PID        int    `json:"pid"`
	Config     string `json:"config"`
	Executable string `json:"executable"`
	Backend    string `json:"backend"`
	Port       int    `json:"port"`
	Version    string `json:"version"`
	Ready      bool   `json:"ready"`
	Bound      bool   `json:"bound"`
	Connected  bool   `json:"connected"`
}

var Current = &Control{}

type Control struct {
	mu          sync.Mutex
	status      Status
	guard       func(bool) error
	drain       func(bool) error
	active      int
	pausedUntil time.Time
}

func (c *Control) Ready() { c.mu.Lock(); c.status.Ready = true; c.mu.Unlock() }
func (c *Control) Connection(bound, connected bool) {
	c.mu.Lock()
	c.status.Bound, c.status.Connected = bound, connected
	c.mu.Unlock()
}
func (c *Control) Drain(fn func(bool) error) { c.mu.Lock(); c.drain = fn; c.mu.Unlock() }
func (c *Control) Guard(fn func(bool) error) { c.mu.Lock(); c.guard = fn; c.mu.Unlock() }
func (c *Control) Handler(stop func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.Method == http.MethodGet && r.URL.Path == "/status" {
			_ = json.NewEncoder(w).Encode(c.status)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		switch r.URL.Path {
		case "/prepare", "/resume", "/stop", "/drain":
			if !c.status.Ready {
				http.Error(w, "Gateway 正在启动，请稍后重试", 409)
				return
			}
			previousPause := c.pausedUntil
			if r.URL.Path == "/resume" {
				c.pausedUntil = time.Time{}
			} else {
				if r.URL.Path == "/drain" {
					c.pausedUntil = time.Now().Add(time.Minute)
				}
				if c.active > 0 && r.URL.Path != "/drain" {
					http.Error(w, "正在等待本地工具调用完成", 409)
					return
				}
				c.pausedUntil = time.Now().Add(time.Minute)
			}
			guard := c.guard
			if r.URL.Path == "/drain" && c.drain != nil {
				guard = c.drain
			}
			if guard != nil {
				if err := guard(r.URL.Path != "/resume"); err != nil {
					if r.URL.Path != "/drain" {
						c.pausedUntil = previousPause
					}
					http.Error(w, err.Error(), 409)
					return
				}
			}
			if r.URL.Path == "/drain" && c.active > 0 {
				http.Error(w, "正在等待本地工具调用完成", 409)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			if r.URL.Path == "/stop" {
				go func() { time.Sleep(100 * time.Millisecond); stop() }()
			}
		default:
			http.NotFound(w, r)
		}
	})
}

func Lock(dir, name string) (func(), error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("另一 Gateway 操作或进程正在运行: %w", err)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}

func (c *Control) Serve(dir string, status Status) (func(), error) {
	unlock, err := Lock(dir, "instance.lock")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "control.sock")
	// Only the process holding instance.lock may replace a stale socket.
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			unlock()
			return nil, errors.New("control.sock 不是 socket，拒绝覆盖")
		}
		if err = os.Remove(path); err != nil {
			unlock()
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		unlock()
		return nil, err
	}
	if err = os.Chmod(path, 0600); err != nil {
		ln.Close()
		unlock()
		return nil, err
	}
	c.mu.Lock()
	c.status = status
	c.mu.Unlock()
	srv := &http.Server{Handler: c.Handler(func() { _ = syscall.Kill(os.Getpid(), syscall.SIGTERM) }), ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return func() { _ = srv.Close(); unlock() }, nil
}

func Request(dir, method, path string) (Status, error) {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", filepath.Join(dir, "control.sock"))
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	req, _ := http.NewRequest(method, "http://gateway"+path, nil)
	resp, err := client.Do(req)
	if err != nil {
		return Status{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 204 {
		var buf [1024]byte
		n, _ := resp.Body.Read(buf[:])
		return Status{}, &ResponseError{Code: resp.StatusCode, Message: string(buf[:n])}
	}
	var state Status
	if resp.StatusCode == 200 {
		err = json.NewDecoder(resp.Body).Decode(&state)
	}
	return state, err
}

type ResponseError struct {
	Code    int
	Message string
}

func (e *ResponseError) Error() string { return e.Message }

// BeginActivity and drain share a mutex to prevent a launch racing a stop.
func (c *Control) BeginActivity() (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.pausedUntil) {
		return nil, errors.New("本机服务正在维护，请完成后重试")
	}
	c.active++
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); c.active--; c.mu.Unlock() }) }, nil
}
