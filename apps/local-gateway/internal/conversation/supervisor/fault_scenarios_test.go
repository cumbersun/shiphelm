package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestConcurrentDuplicateDispatchStartsOnce(t *testing.T) {
	a := &delayedStartAdapter{newFakeAdapter(), make(chan struct{}), make(chan struct{})}
	s, db := newSupervisor(t, 1, a)
	req := request("duplicate", "conversation")
	first := make(chan error, 1)
	go func() { _, err := s.Execute(context.Background(), req); first <- err }()
	<-a.entered
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.Execute(context.Background(), req)
			if err != nil || !result.Duplicate {
				t.Errorf("duplicate=%v err=%v", result, err)
			}
		}()
	}
	wg.Wait()
	close(a.proceed)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	a.results <- provider.RunResult{FinalText: "once", CompletionConfirmed: true}
	waitTerminal(t, db, req.Dispatch.RunID, store.StateCompleted)
	// Recreate the supervisor to prove durable dedup, not only its in-memory map.
	restarted, err := New(db, 1, map[provider.Name]provider.ProviderAdapter{provider.Cursor: a})
	if err != nil {
		t.Fatal(err)
	}
	result, err := restarted.Execute(context.Background(), req)
	if err != nil || !result.Duplicate || result.State != store.StateCompleted {
		t.Fatalf("restart duplicate=%v %v", result, err)
	}
	a.mu.Lock()
	starts := a.starts
	a.mu.Unlock()
	if starts != 1 {
		t.Fatalf("process starts=%d", starts)
	}
	assertSingleTerminal(t, db, req.Dispatch.RunID, protocol.EventRunCompleted)
}

type raceStopAdapter struct{ *fakeAdapter }

func (a *raceStopAdapter) Stop(context.Context, provider.ProcessHandle) error { return nil }
func assertSingleTerminal(t *testing.T, db *store.Store, id string, want protocol.EventName) {
	t.Helper()
	events, err := db.PendingOutbox(context.Background(), id, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range events {
		if protocol.TerminalEvent(e.Name) {
			count++
			if e.Name != want {
				t.Fatalf("terminal=%s", e.Name)
			}
		}
	}
	if count != 1 {
		t.Fatalf("terminal count=%d", count)
	}
	active, err := db.ActiveRuns(context.Background())
	if err != nil || len(active) != 0 {
		t.Fatalf("active ledger remains: %d %v", len(active), err)
	}
}
func TestStopCompletionRaceHasOneDurableOutcome(t *testing.T) {
	for i := 0; i < 30; i++ {
		a := &raceStopAdapter{newFakeAdapter()}
		s, db := newSupervisor(t, 1, a)
		if _, err := s.Execute(context.Background(), request("race", "conversation")); err != nil {
			t.Fatal(err)
		}
		gate := make(chan struct{})
		stopped := make(chan error, 1)
		go func() { <-gate; stopped <- s.Stop(context.Background(), "race", "browser") }()
		go func() {
			<-gate
			a.results <- provider.RunResult{FinalText: "confirmed answer", CompletionConfirmed: true}
		}()
		close(gate)
		if err := <-stopped; err != nil && !errors.Is(err, ErrRunNotActive) {
			t.Fatal(err)
		}
		waitTerminal(t, db, "race", store.StateCompleted)
		assertSingleTerminal(t, db, "race", protocol.EventRunCompleted)
	}
}

// Only this test child is killed. The real Gateway, user CLI processes and databases are never used.
func TestGatewayProcessCrashRecovery(t *testing.T) {
	if path := os.Getenv("CODRIVE_FAULT_CHILD_DB"); path != "" {
		ctx := context.Background()
		db, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		a := &crashProcessAdapter{fakeAdapter: newFakeAdapter()}
		s, err := New(db, 1, map[provider.Name]provider.ProviderAdapter{provider.Cursor: a})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Execute(ctx, request("crash", "conversation")); err != nil {
			t.Fatal(err)
		}
		if _, err = db.AppendEvent(ctx, "crash", protocol.EventText, protocol.EventTextDelta, []byte(`{"text":"durable partial"}`), time.Now()); err != nil {
			t.Fatal(err)
		}
		if os.Getenv("CODRIVE_FAULT_MODE") == "completed" {
			_ = a.process.Process.Kill()
			_ = a.process.Wait()
			a.results <- provider.RunResult{FinalText: strings.Repeat("中文🙂", 100000), CompletionConfirmed: true}
			waitTerminal(t, db, "crash", store.StateCompleted)
		}
		if err = os.WriteFile(path+".ready", []byte("ready"), 0600); err != nil {
			t.Fatal(err)
		}
		select {}
	}
	for _, mode := range []string{"running", "completed"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "crash.db")
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestGatewayProcessCrashRecovery$")
			cmd.Env = append(os.Environ(), "CODRIVE_FAULT_CHILD_DB="+path, "CODRIVE_FAULT_MODE="+mode)
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			deadline := time.Now().Add(10 * time.Second)
			for {
				if _, err = os.Stat(path + ".ready"); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("child not ready")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err = cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			db, err := store.Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			active, err := db.ActiveRuns(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(active) > 0 && active[0].PGID != nil {
				pgid := *active[0].PGID
				t.Cleanup(func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
			}
			before, err := db.PendingOutbox(context.Background(), "crash", 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			adapter := newFakeAdapter()
			restarted, err := New(db, 1, map[provider.Name]provider.ProviderAdapter{provider.Cursor: adapter})
			if err != nil {
				t.Fatal(err)
			}
			orphans, err := restarted.RecoverOrphans(context.Background(), OSProcessVerifier{})
			if err != nil {
				t.Fatal(err)
			}
			want := store.StateCompleted
			if mode == "running" {
				want = store.StateInterrupted
				if len(orphans) != 1 || orphans[0].Reason != "orphan_process_group_reaped" {
					t.Fatalf("orphan recovery=%+v", orphans)
				}
			} else if len(orphans) != 0 {
				t.Fatal("durable completion treated as orphan")
			}
			run, err := db.Run(context.Background(), "crash")
			if err != nil || run.LocalState != want {
				t.Fatalf("run=%+v err=%v", run, err)
			}
			after, err := db.PendingOutbox(context.Background(), "crash", 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(before)
			c, _ := json.Marshal(after)
			if string(b) != string(c) {
				t.Fatal("crash recovery changed durable outbox")
			}
			result, err := restarted.Execute(context.Background(), request("crash", "conversation"))
			if err != nil || !result.Duplicate || result.State != want {
				t.Fatalf("replay=%+v %v", result, err)
			}
			if adapter.starts != 0 {
				t.Fatal("crash replay spawned duplicate process")
			}
			if mode == "completed" {
				assertSingleTerminal(t, db, "crash", protocol.EventRunCompleted)
				if len(after) < 3 {
					t.Fatal("chunked result missing")
				}
			}
			t.Logf("SIGKILL child, mode=%s, state=%s, preserved_events=%d, replacement_processes=0", mode, want, len(after))
		})
	}
}

type crashProcessAdapter struct {
	*fakeAdapter
	process *exec.Cmd
}

func (a *crashProcessAdapter) Start(context.Context, provider.RunInput, provider.EventSink) (provider.ProcessHandle, error) {
	path, err := exec.LookPath("sleep")
	if err != nil {
		return provider.ProcessHandle{}, err
	}
	identity, err := hashExecutable(path)
	if err != nil {
		return provider.ProcessHandle{}, err
	}
	a.process = exec.Command(path, "120")
	a.process.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = a.process.Start(); err != nil {
		return provider.ProcessHandle{}, err
	}
	return provider.ProcessHandle{PID: a.process.Process.Pid, PGID: a.process.Process.Pid, StartedAt: time.Now(), ExecutableIdentity: identity, Done: a.results}, nil
}

func TestMaintenanceReportsZeroCapacityUntilResumed(t *testing.T) {
	a := newFakeAdapter()
	s, _ := newSupervisor(t, 2, a)
	if err := s.PrepareRestart(true); err != nil {
		t.Fatal(err)
	}
	if s.AvailableSlots() != 0 {
		t.Fatal("maintenance gateway advertises free capacity")
	}
	if _, err := s.Execute(context.Background(), request("paused", "conversation")); !errors.Is(err, ErrNoCapacity) {
		t.Fatalf("accepted during maintenance: %v", err)
	}
	if err := s.PrepareRestart(false); err != nil {
		t.Fatal(err)
	}
	if s.AvailableSlots() != 2 {
		t.Fatal("resume did not restore free capacity")
	}
}
