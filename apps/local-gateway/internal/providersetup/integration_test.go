package providersetup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCompletionPublishesAfterProviderRelease(t *testing.T) {
	m, _, _ := managerFixture(t, &fakeDriver{})
	var held atomic.Bool
	m.config.Acquire = func(string) (func(), error) {
		held.Store(true)
		return func() { held.Store(false) }, nil
	}
	changed := make(chan bool, 1)
	m.config.Changed = func() { changed <- held.Load() }
	j, err := m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, j.ID)
	select {
	case locked := <-changed:
		if locked {
			t.Fatal("capability refresh ran inside the provider lock")
		}
	case <-time.After(time.Second):
		t.Fatal("completion did not publish capabilities")
	}
}

func TestSnapshotRestoresTerminalJobAndDoesNotShowBusyProviderAsReady(t *testing.T) {
	d := &fakeDriver{loginStarted: make(chan struct{}), wait: true}
	m, _, _ := managerFixture(t, d)
	j, err := m.Start("codex", "login", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.loginStarted:
	case <-time.After(time.Second):
		t.Fatal("login did not start")
	}
	snapshot, err := m.Snapshot("codex")
	if err != nil || snapshot.Readiness != "preparing" {
		t.Fatalf("active readiness=%s %v", snapshot.Readiness, err)
	}
	if _, err = m.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, j.ID)
	snapshot, err = m.Snapshot("codex")
	if err != nil || snapshot.Job == nil || !snapshot.Job.Terminal() {
		t.Fatalf("terminal operation not recoverable: %+v %v", snapshot.Job, err)
	}
}

func TestExecutionFailureInvalidatesSavedAuthAndPublishesSafeSummary(t *testing.T) {
	m, _, _ := managerFixture(t, &fakeDriver{})
	notified := make(chan struct{}, 1)
	m.config.Changed = func() { notified <- struct{}{} }
	j, err := m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, j.ID)
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("initial capabilities not published")
	}
	if err = m.Invalidate("codex"); err != nil {
		t.Fatal(err)
	}
	s, err := m.Snapshot("codex")
	if err != nil || s.Authentication.State != "unknown" || s.Readiness == "ready" || s.NextAction != "check" {
		t.Fatalf("stale execution auth=%+v %v", s, err)
	}
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("invalidated capabilities not published")
	}
}

func TestFailedInvalidationWriteCannotReuseReadyState(t *testing.T) {
	m, store, _ := managerFixture(t, &fakeDriver{})
	j, err := m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, j.ID)
	if _, err = store.db.Exec(`PRAGMA query_only=ON`); err != nil {
		t.Fatal(err)
	}
	if err = m.Invalidate("codex"); err == nil {
		t.Fatal("read-only store accepted a write")
	}
	s, err := m.Snapshot("codex")
	if err != nil || s.Readiness == "ready" || s.Authentication.State != "unknown" || s.ErrorCode != "local_store_unhealthy" {
		t.Fatalf("failed persistence reused ready state: %+v %v", s, err)
	}
}

func TestTicketConsumerPinsBackendAndSanitizesErrors(t *testing.T) {
	var redirected atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Store(true) }))
	defer other.Close()
	var redirect atomic.Bool
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/local-gateways/setup-ticket/consume" || r.Header.Get("Authorization") != "Bearer device-secret" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		if redirect.Load() {
			http.Redirect(w, r, other.URL, 307)
			return
		}
		var input map[string]string
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["ticket"] != "once" || input["provider"] != "codex" || input["origin"] != "https://codrive.example" {
			t.Error("incorrect ticket exchange body")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": Grant{UserID: "u", GatewayID: "g", Provider: "codex", Origin: "https://codrive.example"}})
	}))
	defer backend.Close()
	consume, err := NewTicketConsumer(backend.URL, "device-secret")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := consume(context.Background(), "once", "codex", "https://codrive.example")
	if err != nil || grant.UserID != "u" {
		t.Fatalf("grant=%+v err=%v", grant, err)
	}
	redirect.Store(true)
	if _, err = consume(context.Background(), "once", "codex", "https://codrive.example"); ErrorCode(err) != "invalid_setup_ticket" || redirected.Load() {
		t.Fatalf("redirect forwarded credentials: %v", err)
	}
}
