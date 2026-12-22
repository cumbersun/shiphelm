package lifecycle

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestControlRejectsBusyAndStartup(t *testing.T) {
	c := &Control{}
	h := c.Handler(func() { t.Error("must not stop") })
	for _, ready := range []bool{false, true} {
		c.status.Ready = ready
		c.Guard(func(bool) error { return errors.New("有任务执行中，请结束任务后重试") })
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/prepare", nil))
		if r.Code != 409 {
			t.Fatal(r.Code)
		}
	}
}
func TestControlPrepareResumeAndStatus(t *testing.T) {
	c := &Control{status: Status{Ready: true, PID: 42}}
	paused := false
	c.Guard(func(value bool) error { paused = value; return nil })
	h := c.Handler(func() {})
	for _, path := range []string{"/prepare", "/resume"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodPost, path, nil))
		if r.Code != 204 || paused != (path == "/prepare") {
			t.Fatal(r.Code, paused)
		}
	}
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/stop", nil))
	if r.Code != 405 {
		t.Fatal(r.Code)
	}
}
