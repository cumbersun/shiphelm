package lifecycle

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestLegacyLaunchCannotRaceDrain(t *testing.T) {
	c := &Control{}
	c.Ready()
	end, err := c.BeginActivity()
	if err != nil {
		t.Fatal(err)
	}
	h := c.Handler(func() {})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/drain", nil))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
	if _, err = c.BeginActivity(); err == nil {
		t.Fatal("accepted during drain")
	}
	end()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/stop", nil))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestDrainClosesBothAdmissionPathsWhileLegacyTaskRuns(t *testing.T) {
	c := &Control{}
	c.Ready()
	done, _ := c.BeginActivity()
	defer done()
	drained := false
	c.Drain(func(pause bool) error { drained = pause; return nil })
	w := httptest.NewRecorder()
	c.Handler(func() {}).ServeHTTP(w, httptest.NewRequest("POST", "/drain", nil))
	if w.Code != 409 || !drained {
		t.Fatalf("status=%d conversation paused=%v", w.Code, drained)
	}
}
func TestRejectedStopKeepsExistingAdmissionState(t *testing.T) {
	c := &Control{}
	c.Ready()
	c.Guard(func(bool) error { return errors.New("busy") })
	w := httptest.NewRecorder()
	c.Handler(func() {}).ServeHTTP(w, httptest.NewRequest("POST", "/stop", nil))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
	done, err := c.BeginActivity()
	if err != nil {
		t.Fatal("rejected stop left launch paused", err)
	}
	done()
}
