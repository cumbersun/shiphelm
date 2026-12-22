package supervisor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"path/filepath"
	"testing"
	"time"
)

type contextAdapter struct {
	*fakeAdapter
	context context.Context
}

func (a *contextAdapter) Start(ctx context.Context, in provider.RunInput, sink provider.EventSink) (provider.ProcessHandle, error) {
	a.context = ctx
	return a.fakeAdapter.Start(ctx, in, sink)
}
func TestAcceptedRunSurvivesDispatchConnectionCancellation(t *testing.T) {
	a := &contextAdapter{fakeAdapter: newFakeAdapter()}
	s, db := newSupervisor(t, 1, a)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := s.Execute(ctx, request("run", "conversation")); err != nil {
		t.Fatal(err)
	}
	cancel()
	if a.context.Err() != nil {
		t.Error("transport disconnect cancelled accepted execution")
	}
	a.results <- provider.RunResult{FinalText: "done"}
	waitTerminal(t, db, "run", store.StateCompleted)
}
func waitTerminal(t *testing.T, db *store.Store, id, state string) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		r, e := db.Run(context.Background(), id)
		if e == nil && r.LocalState == state {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("run %s never reached %s", id, state)
}
func TestTerminalWriteRetriesWithoutReleasingConversation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fault, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer fault.Close()
	a := newFakeAdapter()
	s, _ := New(db, 1, map[provider.Name]provider.ProviderAdapter{provider.Cursor: a})
	if _, err = s.Execute(ctx, request("run", "conversation")); err != nil {
		t.Fatal(err)
	}
	_, err = fault.Exec(`CREATE TRIGGER fail_terminal BEFORE UPDATE OF local_state ON local_runs WHEN NEW.local_state='completed' BEGIN SELECT RAISE(ABORT,'temporary write failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	a.results <- provider.RunResult{FinalText: "saved result"}
	time.Sleep(120 * time.Millisecond)
	if s.AvailableSlots() != 0 {
		t.Error("released execution before saving terminal state")
	}
	if _, err = fault.Exec(`DROP TRIGGER fail_terminal`); err != nil {
		t.Fatal(err)
	}
	waitTerminal(t, db, "run", store.StateCompleted)
	events, err := db.PendingOutbox(ctx, "run", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range events {
		if e.Name == "run.completed" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("terminal count=%d", count)
	}
}
func TestStopStillReapsProviderWhenStoppingWriteFails(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fault, _ := sql.Open("sqlite", path)
	defer fault.Close()
	a := newFakeAdapter()
	s, _ := New(db, 1, map[provider.Name]provider.ProviderAdapter{provider.Cursor: a})
	if _, err = s.Execute(ctx, request("run", "conversation")); err != nil {
		t.Fatal(err)
	}
	if _, err = fault.Exec(`CREATE TRIGGER fail_stopping BEFORE UPDATE OF local_state ON local_runs WHEN NEW.local_state='stopping' BEGIN SELECT RAISE(ABORT,'temporary write failure'); END`); err != nil {
		t.Fatal(err)
	}
	_ = s.Stop(ctx, "run", "browser")
	select {
	case <-a.stop:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("storage fault prevented stopping process")
	}
	waitTerminal(t, db, "run", store.StateStopped)
}

type delayedStartAdapter struct {
	*fakeAdapter
	entered chan struct{}
	proceed chan struct{}
}

func (a *delayedStartAdapter) Start(ctx context.Context, input provider.RunInput, sink provider.EventSink) (provider.ProcessHandle, error) {
	close(a.entered)
	<-a.proceed
	return a.fakeAdapter.Start(ctx, input, sink)
}
func TestStopDuringStartupWaitsForProcessHandle(t *testing.T) {
	a := &delayedStartAdapter{newFakeAdapter(), make(chan struct{}), make(chan struct{})}
	s, db := newSupervisor(t, 1, a)
	started := make(chan error, 1)
	go func() { _, err := s.Execute(context.Background(), request("startup", "conversation")); started <- err }()
	<-a.entered
	stopped := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() { stopped <- s.Stop(ctx, "startup", "browser") }()
	select {
	case err := <-stopped:
		t.Fatalf("stop acknowledged before process ready: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(a.proceed)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	waitTerminal(t, db, "startup", store.StateStopped)
}

func TestFailedRunKeepsPartialAnswer(t *testing.T) {
	a := newFakeAdapter()
	s, db := newSupervisor(t, 1, a)
	if _, err := s.Execute(context.Background(), request("partial", "conversation")); err != nil {
		t.Fatal(err)
	}
	a.results <- provider.RunResult{FinalText: "partial reply", Err: errors.New("execution failed")}
	waitTerminal(t, db, "partial", store.StateFailed)
	events, err := db.PendingOutbox(context.Background(), "partial", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Name == "run.failed" {
			var data map[string]any
			_ = json.Unmarshal(e.Data, &data)
			if data["final_text"] != "partial reply" {
				t.Fatalf("missing partial reply: %s", e.Data)
			}
			return
		}
	}
	t.Fatal("missing failure event")
}

func TestConfirmedCompletionWinsOverLateStop(t *testing.T) {
	a := newFakeAdapter()
	s, db := newSupervisor(t, 1, a)
	if _, err := s.Execute(context.Background(), request("done", "conversation")); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.active["done"].stopping = true
	s.mu.Unlock()
	a.results <- provider.RunResult{FinalText: "done", CompletionConfirmed: true, CleanupError: "signal: terminated"}
	waitTerminal(t, db, "done", store.StateCompleted)
	events, err := db.PendingOutbox(context.Background(), "done", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Name == "run.completed" {
			var data map[string]any
			if err := json.Unmarshal(e.Data, &data); err != nil {
				t.Fatal(err)
			}
			if data["cleanup_error"] != "signal: terminated" || data["completion_confirmed"] != true {
				t.Fatalf("missing diagnostics: %v", data)
			}
			return
		}
	}
	t.Fatal("missing completion event")
}
