package browserws

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDirectoryPickerHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, method, origin, remote, path string
		err                                error
		status, calls                      int
	}{
		{"selected", "POST", "http://localhost:5173", "127.0.0.1:1234", t.TempDir(), nil, 200, 1},
		{"cancelled", "POST", "http://localhost:5173", "127.0.0.1:1234", "", nil, 200, 1},
		{"failed", "POST", "http://localhost:5173", "127.0.0.1:1234", "", errors.New("native picker failed"), 503, 1},
		{"wrong method", "GET", "http://localhost:5173", "127.0.0.1:1234", "", nil, 405, 0},
		{"untrusted origin", "POST", "https://evil.example", "127.0.0.1:1234", "", nil, 403, 0},
		{"missing origin", "POST", "", "127.0.0.1:1234", "", nil, 403, 0},
		{"remote request", "POST", "http://localhost:5173", "192.0.2.1:1234", "", nil, 403, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// No store is needed: choosing a directory must not bind or persist it.
			h := NewFiles(nil, []string{"http://localhost:5173"}, "")
			calls := 0
			h.pickDirectory = func(context.Context) (string, error) { calls++; return tc.path, tc.err }
			r := httptest.NewRequest(tc.method, "/api/execution/v1/workspaces/pick-directory", strings.NewReader("{}"))
			r.RemoteAddr = tc.remote
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || calls != tc.calls {
				t.Fatalf("status=%d calls=%d body=%s", w.Code, calls, w.Body)
			}
			if tc.status == 200 {
				var result struct {
					Data struct {
						Path      string `json:"path"`
						Cancelled bool   `json:"cancelled"`
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.Data.Path != tc.path || result.Data.Cancelled != (tc.path == "") {
					t.Fatalf("unexpected selection: %+v", result.Data)
				}
			}
		})
	}
}

func TestDirectoryPickerStopsWhenBrowserDisconnects(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	started, stopped := make(chan struct{}), make(chan struct{})
	h.pickDirectory = func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return "", ctx.Err()
	}
	server := httptest.NewServer(h)
	defer server.Close()
	defer server.CloseClientConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "POST", server.URL+"/api/execution/v1/workspaces/pick-directory", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Origin", "http://localhost:5173")
	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		if res, err := server.Client().Do(r); err == nil {
			res.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("picker did not open")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("browser disconnect did not cancel native picker")
	}
	<-clientDone
}

func TestDirectoryPickerRejectsConcurrentDialogsAndReleasesAfterCancel(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	started := make(chan struct{}, 1)
	h.pickDirectory = func(ctx context.Context) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		return "", ctx.Err()
	}
	request := func(ctx context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/execution/v1/workspaces/pick-directory", strings.NewReader("{}")).WithContext(ctx)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { request(ctx); close(done) }()
	<-started
	if res := request(context.Background()); res.Code != 409 {
		t.Fatalf("concurrent request: %d", res.Code)
	}
	cancel()
	<-done
	h.pickDirectory = func(context.Context) (string, error) { return "", nil }
	if res := request(context.Background()); res.Code != 200 {
		t.Fatalf("picker lock not released: %d", res.Code)
	}
}
