/**
 * @file apps/local-gateway/internal/conversation/supervisor/supervisor_test.go
 * @module local-gateway/conversation/supervisor
 * @description TDD 验证全机并发、同会话串行、Store-first EventSink、Stop 与旧账本身份核验。
 * @owner Snow-Web3-BE
 */
package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

type fakeAdapter struct {
	mu      sync.Mutex
	starts  int
	stop    chan struct{}
	results chan provider.RunResult
}

func newFakeAdapter() *fakeAdapter {
	return &fakeAdapter{stop: make(chan struct{}), results: make(chan provider.RunResult, 1)}
}
func (f *fakeAdapter) Probe(context.Context) (provider.Capability, error) {
	return provider.Capability{Installed: true}, nil
}
func (f *fakeAdapter) ListModels(context.Context) (provider.ModelCatalog, error) {
	return provider.ModelCatalog{}, nil
}
func (f *fakeAdapter) Start(_ context.Context, _ provider.RunInput, _ provider.EventSink) (provider.ProcessHandle, error) {
	f.mu.Lock()
	f.starts++
	starts := f.starts
	f.mu.Unlock()
	pid := 100 + starts
	return provider.ProcessHandle{PID: pid, PGID: pid, StartedAt: time.Now().UTC(), ExecutableIdentity: "sha256:test", Done: f.results}, nil
}
func (f *fakeAdapter) Resume(ctx context.Context, input provider.RunInput, _ string, sink provider.EventSink) (provider.ProcessHandle, error) {
	return f.Start(ctx, input, sink)
}
func (f *fakeAdapter) Stop(context.Context, provider.ProcessHandle) error {
	select {
	case <-f.stop:
	default:
		close(f.stop)
	}
	f.results <- provider.RunResult{ExitCode: -1}
	return nil
}

func newSupervisor(t *testing.T, max int, adapter provider.ProviderAdapter) (*Supervisor, *store.Store) {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "conversation-v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	supervisor, err := New(s, max, map[provider.Name]provider.ProviderAdapter{provider.Cursor: adapter})
	if err != nil {
		t.Fatal(err)
	}
	return supervisor, s
}

func request(runID, conversationID string) ExecutionRequest {
	return ExecutionRequest{Dispatch: store.DispatchRecord{RunID: runID, ConversationID: conversationID, DispatchVersion: 1, PayloadSHA256: []byte(runID + "-hash"), ExecutionBootID: "boot-1", Provider: "cursor"}, Input: provider.RunInput{Provider: provider.Cursor, Prompt: "hello"}}
}

func TestSupervisorEnforcesConversationAndGlobalCapacity(t *testing.T) {
	adapter := newFakeAdapter()
	s, _ := newSupervisor(t, 1, adapter)
	if _, err := s.Execute(context.Background(), request("run-1", "conversation-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute(context.Background(), request("run-2", "conversation-1")); !errors.Is(err, ErrConversationBusy) {
		t.Fatalf("expected conversation busy, got %v", err)
	}
	if _, err := s.Execute(context.Background(), request("run-3", "conversation-2")); !errors.Is(err, ErrNoCapacity) {
		t.Fatalf("expected no capacity, got %v", err)
	}
	duplicate, err := s.Execute(context.Background(), request("run-1", "conversation-1"))
	if err != nil || !duplicate.Duplicate {
		t.Fatalf("duplicate=%+v err=%v", duplicate, err)
	}
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	if adapter.starts != 1 {
		t.Fatalf("starts=%d", adapter.starts)
	}
}

func TestSupervisorStopWritesStoppingAndTerminal(t *testing.T) {
	adapter := newFakeAdapter()
	s, durable := newSupervisor(t, 2, adapter)
	if _, err := s.Execute(context.Background(), request("run-1", "conversation-1")); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(context.Background(), "run-1", "user"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		run, _ := durable.Run(context.Background(), "run-1")
		if run.LocalState == store.StateStopped {
			outbox, err := durable.PendingOutbox(context.Background(), "run-1", 0, 10)
			if err != nil || len(outbox) != 3 {
				t.Fatalf("outbox=%+v err=%v", outbox, err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run did not stop")
}

func TestSupervisorShutdownStopsManagedRunsBeforeStoreClose(t *testing.T) {
	adapter := newFakeAdapter()
	s, durable := newSupervisor(t, 2, adapter)
	if _, err := s.Execute(context.Background(), request("run-shutdown", "conversation-1")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	run, err := durable.Run(context.Background(), "run-shutdown")
	if err != nil || run.LocalState != store.StateStopped || s.AvailableSlots() != 2 {
		t.Fatalf("run=%+v slots=%d err=%v", run, s.AvailableSlots(), err)
	}
}

func TestSupervisorRebuildsCodexSessionOnceAfterExplicitResumeRejection(t *testing.T) {
	adapter := newFakeAdapter()
	durable, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "conversation-v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = durable.Close() })
	s, err := New(durable, 2, map[provider.Name]provider.ProviderAdapter{provider.Codex: adapter})
	if err != nil {
		t.Fatal(err)
	}
	req := request("run-rebuild", "conversation-rebuild")
	req.Dispatch.Provider = string(provider.Codex)
	req.Input.Provider = provider.Codex
	req.Input.SessionID = "missing-thread"
	if _, err := s.Execute(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	adapter.results <- provider.RunResult{ExitCode: 1, ResumeRejected: true, Err: errors.New("thread not found")}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		adapter.mu.Lock()
		starts := adapter.starts
		adapter.mu.Unlock()
		if starts == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	adapter.mu.Lock()
	starts := adapter.starts
	adapter.mu.Unlock()
	if starts != 2 {
		t.Fatalf("fresh-session starts=%d, want 2", starts)
	}

	adapter.results <- provider.RunResult{ExitCode: 0, FinalText: "rebuilt"}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		run, _ := durable.Run(context.Background(), "run-rebuild")
		if run.LocalState == store.StateCompleted {
			outbox, outboxErr := durable.PendingOutbox(context.Background(), "run-rebuild", 0, 10)
			if outboxErr != nil {
				t.Fatal(outboxErr)
			}
			if len(outbox) != 2 {
				t.Fatalf("outbox=%+v; rebuild must not add a second run.started", outbox)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("rebuilt run did not complete")
}

func TestSupervisorDoesNotRebuildResumeAfterSemanticActivity(t *testing.T) {
	adapter := newFakeAdapter()
	durable, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "conversation-v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = durable.Close() })
	s, err := New(durable, 2, map[provider.Name]provider.ProviderAdapter{provider.Codex: adapter})
	if err != nil {
		t.Fatal(err)
	}
	req := request("run-no-rebuild", "conversation-no-rebuild")
	req.Dispatch.Provider = string(provider.Codex)
	req.Input.Provider = provider.Codex
	req.Input.SessionID = "existing-thread"
	if _, err := s.Execute(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	adapter.results <- provider.RunResult{ExitCode: 1, ResumeRejected: true, SemanticActivity: true, Err: errors.New("late rejection")}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		run, _ := durable.Run(context.Background(), "run-no-rebuild")
		if run.LocalState == store.StateFailed {
			adapter.mu.Lock()
			starts := adapter.starts
			adapter.mu.Unlock()
			if starts != 1 {
				t.Fatalf("starts=%d, want 1", starts)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run did not fail")
}

type fakeVerifier struct{ matched, killed []string }

func (v *fakeVerifier) Matches(_ context.Context, run store.ActiveRun) bool {
	v.matched = append(v.matched, run.RunID)
	return run.RunID == "run-owned"
}
func (v *fakeVerifier) KillGroup(_ context.Context, run store.ActiveRun) error {
	v.killed = append(v.killed, run.RunID)
	return nil
}

func TestRecoverOrphansKillsOnlyVerifiedProcessIdentity(t *testing.T) {
	adapter := newFakeAdapter()
	s, durable := newSupervisor(t, 2, adapter)
	for _, id := range []string{"run-owned", "run-reused-pid"} {
		dispatch := request(id, "conversation-"+id).Dispatch
		if _, err := durable.AcceptDispatch(context.Background(), dispatch); err != nil {
			t.Fatal(err)
		}
		if _, err := durable.MarkStarted(context.Background(), id, store.ProcessIdentity{PID: 10, PGID: 10, StartedAt: time.Now(), ExecutableIdentity: "sha256:test"}, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
	verifier := &fakeVerifier{}
	orphans, err := s.RecoverOrphans(context.Background(), verifier)
	if err != nil || len(orphans) != 2 || len(verifier.killed) != 1 || verifier.killed[0] != "run-owned" {
		t.Fatalf("orphans=%+v killed=%+v err=%v", orphans, verifier.killed, err)
	}
	// A second crash before the platform handshake must not forget the first
	// recovery or attempt to kill a process whose PID may have been reused.
	again, err := s.RecoverOrphans(context.Background(), verifier)
	if err != nil || len(again) != 2 || len(verifier.killed) != 1 {
		t.Fatalf("recovery was lost on second boot: orphans=%+v killed=%+v err=%v", again, verifier.killed, err)
	}
}

type retryStopAdapter struct {
	*fakeAdapter
	attempts int
}

func (a *retryStopAdapter) Stop(ctx context.Context, h provider.ProcessHandle) error {
	a.attempts++
	if a.attempts == 1 {
		return errors.New("temporary interrupt failure")
	}
	return a.fakeAdapter.Stop(ctx, h)
}
func TestSupervisorStopCanRetryAfterAdapterFailure(t *testing.T) {
	adapter := &retryStopAdapter{fakeAdapter: newFakeAdapter()}
	s, db := newSupervisor(t, 1, adapter)
	if _, err := s.Execute(context.Background(), request("run-retry", "conversation")); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(context.Background(), "run-retry", "browser"); err == nil {
		t.Fatal("expected first stop failure")
	}
	if err := s.Stop(context.Background(), "run-retry", "browser"); err != nil {
		t.Fatal(err)
	}
	if adapter.attempts != 2 {
		t.Fatalf("stop retry skipped, attempts=%d", adapter.attempts)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		run, _ := db.Run(context.Background(), "run-retry")
		if run.LocalState == store.StateStopped {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("retry did not stop the process")
}

func TestSupervisorProviderCancellationIsStopped(t *testing.T) {
	adapter := newFakeAdapter()
	s, durable := newSupervisor(t, 1, adapter)
	if _, err := s.Execute(context.Background(), request("run-cancel", "conversation-cancel")); err != nil {
		t.Fatal(err)
	}
	adapter.results <- provider.RunResult{Err: fmt.Errorf("codex interrupted: %w", context.Canceled)}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		row, _ := durable.Run(context.Background(), "run-cancel")
		if row.LocalState == store.StateStopped {
			return
		}
		if row.LocalState == store.StateFailed {
			t.Fatal("provider cancellation presented as failure")
		}
		time.Sleep(time.Millisecond * 10)
	}
	t.Fatal("cancellation did not settle")
}

func TestCursorRebuildOnlyOnceWithoutActivity(t *testing.T) {
	for _, activity := range []bool{false, true} {
		t.Run(fmt.Sprint(activity), func(t *testing.T) {
			a := newFakeAdapter()
			s, db := newSupervisor(t, 1, a)
			req := request("cursor-rebuild", "conversation")
			req.Input.SessionID = "missing"
			if _, err := s.Execute(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			a.results <- provider.RunResult{ResumeRejected: true, SemanticActivity: activity, Err: errors.New("Session missing not found")}
			if !activity {
				deadline := time.Now().Add(time.Second)
				starts := 0
				for time.Now().Before(deadline) {
					a.mu.Lock()
					starts = a.starts
					a.mu.Unlock()
					if starts == 2 {
						break
					}
					time.Sleep(time.Millisecond)
				}
				if starts != 2 {
					t.Fatalf("starts=%d want 2", starts)
				}
				a.results <- provider.RunResult{ResumeRejected: true, Err: errors.New("second failure")}
			}
			waitTerminal(t, db, "cursor-rebuild", store.StateFailed)
			a.mu.Lock()
			defer a.mu.Unlock()
			want := 2
			if activity {
				want = 1
			}
			if a.starts != want {
				t.Fatalf("starts=%d want %d", a.starts, want)
			}
		})
	}
}

type cursorRecoveryAdapter struct {
	*fakeAdapter
	inputs chan provider.RunInput
}

func (a *cursorRecoveryAdapter) Resume(ctx context.Context, in provider.RunInput, id string, sink provider.EventSink) (provider.ProcessHandle, error) {
	return a.fakeAdapter.Start(ctx, in, sink)
}
func (a *cursorRecoveryAdapter) Start(ctx context.Context, in provider.RunInput, sink provider.EventSink) (provider.ProcessHandle, error) {
	a.inputs <- in
	if err := sink.Emit(ctx, provider.SinkEvent{EventType: protocol.EventProviderSession, Name: protocol.EventProviderSessionUpdated, Data: json.RawMessage(`{"session_id":"new-cursor-session"}`)}); err != nil {
		return provider.ProcessHandle{}, err
	}
	return a.fakeAdapter.Start(ctx, in, sink)
}
func TestCursorRebuildKeepsRunAndUpdatesSession(t *testing.T) {
	a := &cursorRecoveryAdapter{newFakeAdapter(), make(chan provider.RunInput, 1)}
	s, db := newSupervisor(t, 1, a)
	req := request("cursor-recovered", "conversation")
	req.Input.SessionID = "missing"
	req.Input.Workspace = "/fixture"
	req.Input.PermissionMode = "ask"
	if _, err := s.Execute(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	a.results <- provider.RunResult{ResumeRejected: true, Err: errors.New("Session missing not found")}
	select {
	case in := <-a.inputs:
		if in.SessionID != "" || in.Prompt != req.Input.Prompt || in.Workspace != req.Input.Workspace || in.PermissionMode != "ask" {
			t.Fatalf("changed request: %+v", in)
		}
	case <-time.After(time.Second):
		t.Fatal("no fresh session")
	}
	a.results <- provider.RunResult{CompletionConfirmed: true, FinalText: "answer"}
	waitTerminal(t, db, "cursor-recovered", store.StateCompleted)
	run, err := db.Run(context.Background(), "cursor-recovered")
	if err != nil || run.ProviderSessionIDAfter == nil || *run.ProviderSessionIDAfter != "new-cursor-session" {
		t.Fatalf("session not persisted: %+v %v", run, err)
	}
	events, err := db.PendingOutbox(context.Background(), "cursor-recovered", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[protocol.EventName]int{}
	for _, e := range events {
		counts[e.Name]++
	}
	if counts[protocol.EventRunStarted] != 1 || counts[protocol.EventRunCompleted] != 1 || counts["provider_session.rebuilding"] != 1 || counts[protocol.EventRunFailed] != 0 {
		t.Fatalf("events=%v", counts)
	}
	if _, err := s.Execute(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.starts != 2 {
		t.Fatalf("duplicate execution starts=%d", a.starts)
	}
}

func TestCursorQuotaAfterRebuildFailsWithoutRetry(t *testing.T) {
	a := &cursorRecoveryAdapter{newFakeAdapter(), make(chan provider.RunInput, 1)}
	s, db := newSupervisor(t, 1, a)
	req := request("cursor-quota", "conversation")
	req.Input.SessionID = "missing"
	if _, err := s.Execute(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	a.results <- provider.RunResult{ResumeRejected: true, Err: errors.New("Session missing not found")}
	select {
	case <-a.inputs:
	case <-time.After(time.Second):
		t.Fatal("no fresh session")
	}
	a.results <- provider.RunResult{FailureCode: "provider_quota_exhausted", SemanticActivity: true, FinalText: "Upgrade your plan to continue", Err: errors.New("Upgrade your plan to continue")}
	waitTerminal(t, db, "cursor-quota", store.StateFailed)
	events, err := db.PendingOutbox(context.Background(), "cursor-quota", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, e := range events {
		if e.Name == protocol.EventRunCompleted {
			t.Fatal("quota marked completed")
		}
		if e.Name == protocol.EventRunFailed {
			failed++
			var data map[string]any
			if err := json.Unmarshal(e.Data, &data); err != nil {
				t.Fatal(err)
			}
			if data["error_code"] != "provider_quota_exhausted" || data["error_message"] != "Upgrade your plan to continue" {
				t.Fatalf("diagnostic lost: %v", data)
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if failed != 1 || a.starts != 2 {
		t.Fatalf("failed=%d starts=%d", failed, a.starts)
	}
}

type interactionAdapter struct {
	*fakeAdapter
	input chan provider.RunInput
}

func (a *interactionAdapter) Start(ctx context.Context, in provider.RunInput, sink provider.EventSink) (provider.ProcessHandle, error) {
	a.input <- in
	return a.fakeAdapter.Start(ctx, in, sink)
}
func TestCursorInteractionPersistsRequestAndAnswer(t *testing.T) {
	a := &interactionAdapter{newFakeAdapter(), make(chan provider.RunInput, 1)}
	s, db := newSupervisor(t, 1, a)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.Execute(ctx, request("cursor-interaction", "conversation")); err != nil {
		t.Fatal(err)
	}
	input := <-a.input
	done := make(chan error, 1)
	go func() {
		response, err := input.RequestInteraction(ctx, "cursor/create_plan", map[string]any{"toolCallId": "tool", "plan": "Verify then implement"})
		if err == nil && response.Outcome != "rejected" {
			err = errors.New("wrong response")
		}
		done <- err
	}()
	var pending []provider.ApprovalRequest
	for i := 0; i < 100; i++ {
		pending = s.PendingApprovals("cursor-interaction")
		if len(pending) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(pending) != 1 {
		t.Fatal("missing interaction")
	}
	if err := s.DecideInteraction("cursor-interaction", pending[0].ID, provider.InteractionResponse{Outcome: "rejected"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	events, err := db.PendingOutbox(ctx, "cursor-interaction", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	requested, resolved := false, false
	for _, e := range events {
		var payload map[string]any
		_ = json.Unmarshal(e.Data, &payload)
		if e.Name == "interaction.requested" {
			requested = payload["kind"] == "cursor/create_plan"
		}
		if e.Name == "interaction.resolved" {
			resolved = payload["response"].(map[string]any)["outcome"] == "rejected"
		}
	}
	if !requested || !resolved {
		t.Fatalf("missing persisted interaction: %+v", events)
	}
	if err := s.Stop(ctx, "cursor-interaction", "user"); err != nil {
		t.Fatal(err)
	}
}

func TestCodexSecretInteractionPersistsRedactedAnswer(t *testing.T) {
	a := &interactionAdapter{newFakeAdapter(), make(chan provider.RunInput, 1)}
	s, db := newSupervisor(t, 1, a)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.Execute(ctx, request("codex-interaction", "conversation")); err != nil {
		t.Fatal(err)
	}
	input := <-a.input
	done := make(chan error, 1)
	go func() {
		response, err := input.RequestInteraction(ctx, "codex/request_user_input", map[string]any{"toolCallId": "tool", "questions": []any{map[string]any{"id": "secret", "prompt": "Credential", "allowText": true, "isSecret": true}}})
		if err == nil && (response.Outcome != "answered" || len(response.Answers) != 1 || response.Answers[0].Text != "fixture-private-answer") {
			err = errors.New("wrong response")
		}
		done <- err
	}()
	var pending []provider.ApprovalRequest
	for i := 0; i < 100; i++ {
		pending = s.PendingApprovals("codex-interaction")
		if len(pending) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(pending) != 1 {
		t.Fatal("missing interaction")
	}
	if err := s.DecideInteraction("codex-interaction", pending[0].ID, provider.InteractionResponse{Outcome: "answered", Answers: []provider.CursorAnswer{{QuestionID: "secret", Text: "fixture-private-answer"}}}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	events, err := db.PendingOutbox(ctx, "codex-interaction", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	requested, resolved := false, false
	for _, e := range events {
		if strings.Contains(string(e.Data), "fixture-private-answer") {
			t.Fatal("secret leaked into persisted outbox")
		}
		var payload map[string]any
		_ = json.Unmarshal(e.Data, &payload)
		if e.Name == "interaction.requested" {
			requested = payload["kind"] == "codex/request_user_input"
		}
		if e.Name == "interaction.resolved" {
			resolved = payload["response"].(map[string]any)["outcome"] == "answered" && strings.Contains(string(e.Data), "已隐藏")
		}
	}
	if !requested || !resolved {
		t.Fatalf("missing persisted interaction: %+v", events)
	}
	if err := s.Stop(ctx, "codex-interaction", "user"); err != nil {
		t.Fatal(err)
	}
}
