/**
 * @file apps/local-gateway/internal/conversation/supervisor/supervisor.go
 * @module local-gateway/conversation/supervisor
 * @description 编排 Store-first Run 执行、全机并发、同会话串行、Stop 和 terminal 收敛。
 * @owner Snow-Web3-BE
 */
package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"log"
	"sync"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

var (
	ErrConversationBusy  = errors.New("conversation already has an active run")
	ErrNoCapacity        = errors.New("gateway has no execution capacity")
	ErrProviderSetupBusy = errors.New("当前工具正在准备，请稍后重试")
	ErrProviderMissing    = errors.New("provider adapter unavailable")
	ErrRunNotActive       = errors.New("run is not active")
	ErrCredentialsRevoked = errors.New("gateway device credentials revoked")
)

type ExecutionRequest struct {
	Dispatch store.DispatchRecord
	Input    provider.RunInput
}

type ExecutionResult struct {
	Duplicate bool
	State     string
}

type activeExecution struct {
	conversationID string
	adapter        provider.ProviderAdapter
	handle         provider.ProcessHandle
	request        ExecutionRequest
	sink           provider.EventSink
	freshRetried   bool
	stopping       bool
	stopInFlight   bool
	cancel         context.CancelFunc
	ready          chan struct{}
	finishing      bool
}

type Supervisor struct {
	approvals     *provider.ApprovalBroker
	store         *store.Store
	maxSlots      int
	adapters      map[provider.Name]provider.ProviderAdapter
	mu            sync.Mutex
	active        map[string]*activeExecution
	conversations map[string]string
	pausedUntil   time.Time
	revoked       bool
	providerSetup map[provider.Name]bool
}

// AcquireProviderSetup reserves a Provider atomically with dispatch admission.
// The caller releases it only after every setup child has exited.
func (s *Supervisor) AcquireProviderSetup(name string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := provider.Name(name)
	if s.revoked || time.Now().Before(s.pausedUntil) || s.providerSetup[key] {
		return nil, ErrProviderSetupBusy
	}
	for _, execution := range s.active {
		if execution.request.Input.Provider == key {
			return nil, ErrProviderSetupBusy
		}
	}
	if s.providerSetup == nil {
		s.providerSetup = map[provider.Name]bool{}
	}
	s.providerSetup[key] = true
	var once sync.Once
	return func() { once.Do(func() { s.mu.Lock(); delete(s.providerSetup, key); s.mu.Unlock() }) }, nil
}

// Pause dispatch atomically with the active-run check. The lease expires if a
// binding CLI crashes, so a failed management command cannot strand the server.
func (s *Supervisor) PrepareRestart(pause bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !pause {
		s.pausedUntil = time.Time{}
		return nil
	}
	if len(s.active) > 0 || len(s.providerSetup) > 0 {
		return errors.New("有任务执行中，请结束任务后再绑定、停止或重启")
	}
	s.pausedUntil = time.Now().Add(time.Minute)
	return nil
}

// Drain prevents new dispatch while accepted runs finish. The updater renews
// this lease; a crashed updater never permanently blocks execution.
func (s *Supervisor) Drain(pause bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !pause {
		s.pausedUntil = time.Time{}
		return nil
	}
	s.pausedUntil = time.Now().Add(time.Minute)
	if len(s.active) > 0 || len(s.providerSetup) > 0 {
		return errors.New("正在等待任务完成")
	}
	return nil
}

func New(durable *store.Store, maxSlots int, adapters map[provider.Name]provider.ProviderAdapter) (*Supervisor, error) {
	if durable == nil {
		return nil, errors.New("durable store is required")
	}
	if maxSlots <= 0 {
		maxSlots = 20
	}
	if maxSlots > 20 {
		return nil, errors.New("max execution slots cannot exceed 20")
	}
	return &Supervisor{approvals: provider.NewApprovalBroker(), store: durable, maxSlots: maxSlots, adapters: adapters, active: map[string]*activeExecution{}, conversations: map[string]string{}}, nil
}

func (s *Supervisor) AvailableSlots() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revoked || time.Now().Before(s.pausedUntil) {
		return 0
	}
	available := s.maxSlots - len(s.active)
	if available < 0 {
		return 0
	}
	return available
}

func (s *Supervisor) Execute(ctx context.Context, request ExecutionRequest) (ExecutionResult, error) {
	request.Input.ConversationID = request.Dispatch.ConversationID
	request.Input.RunID = request.Dispatch.RunID
	s.mu.Lock()
	if s.revoked {
		s.mu.Unlock()
		return ExecutionResult{}, ErrCredentialsRevoked
	}
	if time.Now().Before(s.pausedUntil) {
		s.mu.Unlock()
		return ExecutionResult{}, ErrNoCapacity
	}
	if current := s.active[request.Dispatch.RunID]; current != nil {
		s.mu.Unlock()
		return ExecutionResult{Duplicate: true, State: store.StateRunning}, nil
	}
	if s.providerSetup[request.Input.Provider] {
		s.mu.Unlock()
		return ExecutionResult{}, ErrProviderSetupBusy
	}
	if _, busy := s.conversations[request.Dispatch.ConversationID]; busy {
		s.mu.Unlock()
		return ExecutionResult{}, ErrConversationBusy
	}
	if len(s.active) >= s.maxSlots {
		s.mu.Unlock()
		return ExecutionResult{}, ErrNoCapacity
	}
	adapter := s.adapters[request.Input.Provider]
	if adapter == nil {
		s.mu.Unlock()
		return ExecutionResult{}, ErrProviderMissing
	}
	// Transport cancellation must not own an accepted local process. Shutdown and
	// explicit Stop remain responsible for reaping it.
	runCtx, cancelRun := context.WithCancel(context.WithoutCancel(ctx))
	reserved := &activeExecution{conversationID: request.Dispatch.ConversationID, adapter: adapter, request: request, cancel: cancelRun, ready: make(chan struct{})}
	s.active[request.Dispatch.RunID] = reserved
	s.conversations[request.Dispatch.ConversationID] = request.Dispatch.RunID
	s.mu.Unlock()

	defer close(reserved.ready)
	release := func() { cancelRun(); s.release(request.Dispatch.RunID) }
	accepted, err := s.store.AcceptDispatch(ctx, request.Dispatch)
	if err != nil {
		release()
		return ExecutionResult{}, err
	}
	if accepted.Duplicate {
		release()
		return ExecutionResult{Duplicate: true, State: accepted.State}, nil
	}

	sink := &storeSink{store: s.store, runID: request.Dispatch.RunID}
	reserved.sink = sink
	request.Input.RequestApproval = func(ctx context.Context, kind string, details map[string]any) (bool, error) {
		auditID := uuid.NewString()
		data, _ := json.Marshal(map[string]any{"approval_id": auditID, "kind": kind, "details": details})
		if err := sink.Emit(ctx, provider.SinkEvent{EventType: protocol.EventDiagnostic, Name: "approval.requested", Data: data}); err != nil {
			return false, err
		}
		allow, err := s.approvals.Request(ctx, request.Dispatch.RunID, kind, details)
		data, _ = json.Marshal(map[string]any{"approval_id": auditID, "kind": kind, "allowed": allow && err == nil})
		if auditErr := sink.Emit(context.WithoutCancel(ctx), provider.SinkEvent{EventType: protocol.EventDiagnostic, Name: "approval.resolved", Data: data}); auditErr != nil {
			return false, auditErr
		}
		return allow, err
	}
	reserved.request.Input.RequestApproval = request.Input.RequestApproval
	request.Input.RequestInteraction = func(ctx context.Context, kind string, details map[string]any) (provider.InteractionResponse, error) {
		auditID := uuid.NewString()
		data, _ := json.Marshal(map[string]any{"interaction_id": auditID, "kind": kind, "details": details})
		if err := sink.Emit(ctx, provider.SinkEvent{EventType: protocol.EventDiagnostic, Name: "interaction.requested", Data: data}); err != nil {
			return provider.InteractionResponse{}, err
		}
		response, err := s.approvals.RequestInteraction(ctx, request.Dispatch.RunID, kind, details)
		if err != nil {
			response = provider.InteractionResponse{Outcome: "cancelled"}
		}
		data, _ = json.Marshal(map[string]any{"interaction_id": auditID, "kind": kind, "response": provider.InteractionAuditResponse(kind, details, response)})
		if auditErr := sink.Emit(context.WithoutCancel(ctx), provider.SinkEvent{EventType: protocol.EventDiagnostic, Name: "interaction.resolved", Data: data}); auditErr != nil {
			return provider.InteractionResponse{}, auditErr
		}
		return response, err
	}
	reserved.request.Input.RequestInteraction = request.Input.RequestInteraction

	var handle provider.ProcessHandle
	if request.Input.SessionID != "" {
		handle, err = adapter.Resume(runCtx, request.Input, request.Input.SessionID, sink)
	} else {
		handle, err = adapter.Start(runCtx, request.Input, sink)
	}
	if err != nil {
		s.failAccepted(request.Dispatch.RunID, "provider_start_failed", err)
		return ExecutionResult{}, err
	}
	s.mu.Lock()
	reserved.handle = handle
	s.mu.Unlock()
	startedData, _ := json.Marshal(map[string]any{"provider": request.Input.Provider, "model": nullableString(request.Input.Model), "workspace_ref": request.Dispatch.WorkspaceRef})
	if _, err := s.store.MarkStarted(runCtx, request.Dispatch.RunID, store.ProcessIdentity{PID: handle.PID, PGID: handle.PGID, StartedAt: handle.StartedAt, ExecutableIdentity: handle.ExecutableIdentity}, startedData); err != nil {
		_ = adapter.Stop(context.Background(), handle)
		s.failAccepted(request.Dispatch.RunID, "local_store_write_failed", err)
		return ExecutionResult{}, err
	}
	go s.await(request.Dispatch.RunID, handle)
	s.mu.Lock()
	stopping := reserved.stopping
	s.mu.Unlock()
	if stopping {
		go func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = s.Stop(stopCtx, request.Dispatch.RunID, "pending_stop")
		}()
	}
	return ExecutionResult{State: store.StateRunning}, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (s *Supervisor) await(runID string, handle provider.ProcessHandle) {
	result, ok := <-handle.Done
	if !ok {
		result.Err = errors.New("provider result channel closed")
	}
	s.mu.Lock()
	active := s.active[runID]
	stopping := active != nil && active.stopping
	shouldRebuild := active != nil &&
		(active.request.Input.Provider == provider.Codex || active.request.Input.Provider == provider.Cursor) &&
		active.request.Input.SessionID != "" &&
		result.ResumeRejected && !result.SemanticActivity &&
		!active.freshRetried && !stopping
	if shouldRebuild {
		active.freshRetried = true
	}
	s.mu.Unlock()
	if shouldRebuild {
		if active.request.Input.Provider == provider.Cursor {
			message := ""
			if result.Err != nil {
				message = result.Err.Error()
			}
			data, _ := json.Marshal(map[string]any{"provider": "cursor", "previous_session_id": active.request.Input.SessionID, "error_message": message, "history_restored": false})
			if err := active.sink.Emit(context.Background(), provider.SinkEvent{EventType: protocol.EventDiagnostic, Name: "provider_session.rebuilding", Data: data}); err != nil {
				s.failAccepted(runID, "local_store_write_failed", err)
				return
			}
		}
		s.rebuildFreshSession(runID, active)
		return
	}
	state, name := store.StateCompleted, protocol.EventRunCompleted
	data := map[string]any{"exit_code": result.ExitCode, "final_text": result.FinalText}
	if result.CompletionConfirmed {
		data["completion_confirmed"] = true
	}
	if result.CleanupError != "" {
		data["cleanup_error"] = result.CleanupError
		data["cleanup_stage"] = "after_completion"
	}
	if stopping && !result.CompletionConfirmed {
		state, name = store.StateStopped, protocol.EventRunStopped
		data = map[string]any{"exit_code": result.ExitCode, "stop_method": "process_group", "final_text": result.FinalText}
	} else if errors.Is(result.Err, context.Canceled) {
		state, name = store.StateStopped, protocol.EventRunStopped
		data = map[string]any{"exit_code": result.ExitCode, "stop_method": "provider_cancelled", "final_text": result.FinalText}
	} else if result.Err != nil {
		state, name = store.StateFailed, protocol.EventRunFailed
		code := result.FailureCode
		if code == "" {
			code = "provider_failed"
		}
		data = map[string]any{"error_code": code, "error_message": result.Err.Error(), "exit_code": result.ExitCode, "final_text": result.FinalText}
	}
	payload, _ := json.Marshal(data)
	s.finish(runID, state, name, payload)
}

func (s *Supervisor) rebuildFreshSession(runID string, active *activeExecution) {
	input := active.request.Input
	input.SessionID = ""
	handle, err := active.adapter.Start(context.Background(), input, active.sink)
	if err != nil {
		s.failAccepted(runID, "provider_fresh_session_failed", err)
		return
	}
	identity := store.ProcessIdentity{PID: handle.PID, PGID: handle.PGID, StartedAt: handle.StartedAt, ExecutableIdentity: handle.ExecutableIdentity}
	storeCtx, storeCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer storeCancel()
	if err := s.store.ReplaceActiveProcess(storeCtx, runID, identity); err != nil {
		_ = active.adapter.Stop(context.Background(), handle)
		s.failAccepted(runID, "local_store_write_failed", err)
		return
	}
	s.mu.Lock()
	current := s.active[runID]
	if current == nil {
		s.mu.Unlock()
		_ = active.adapter.Stop(context.Background(), handle)
		return
	}
	current.handle = handle
	stopping := current.stopping
	s.mu.Unlock()
	if stopping {
		_ = active.adapter.Stop(context.Background(), handle)
	}
	go s.await(runID, handle)
}

func (s *Supervisor) failAccepted(runID, code string, cause error) {
	payload, _ := json.Marshal(map[string]any{"error_code": code, "error_message": cause.Error(), "exit_code": -1})
	go s.finish(runID, store.StateFailed, protocol.EventRunFailed, payload)
}

// Keep the conversation reserved until its terminal event is durable. Each
// attempt is bounded; a transient disk/lock failure must not discard the result.
// On process restart, any remaining active ledger is reconciled as interrupted.
func (s *Supervisor) finish(runID, state string, name protocol.EventName, payload []byte) {
	s.mu.Lock()
	if active := s.active[runID]; active != nil {
		active.finishing = true
		active.cancel()
	}
	s.mu.Unlock()
	emittedAt := time.Now()
	delay := 100 * time.Millisecond
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := s.store.Complete(ctx, runID, state, name, payload, emittedAt)
		cancel()
		if err == nil {
			s.release(runID)
			return
		}
		log.Printf("[conversation] terminal persistence pending run=%s: %v", runID, err)
		if errors.Is(err, store.ErrStoreClosed) {
			return
		}
		time.Sleep(delay)
		delay = min(delay*2, 5*time.Second)
	}
}

func (s *Supervisor) release(runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if active := s.active[runID]; active != nil {
		active.cancel()
		delete(s.conversations, active.conversationID)
	}
	delete(s.active, runID)
}

func (s *Supervisor) Stop(ctx context.Context, runID, requestedBy string) error {
	s.mu.Lock()
	active := s.active[runID]
	if active == nil {
		s.mu.Unlock()
		return ErrRunNotActive
	}
	if active.stopInFlight || active.finishing {
		s.mu.Unlock()
		return nil
	}
	firstStop := !active.stopping
	active.stopping = true
	active.stopInFlight = true
	ready := active.ready
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		active.stopInFlight = false
		s.mu.Unlock()
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		active.cancel()
		return ctx.Err()
	}
	s.mu.Lock()
	handle := active.handle
	finishing := active.finishing
	s.mu.Unlock()
	if finishing || handle.Done == nil {
		return nil
	}
	if firstStop {
		payload, _ := json.Marshal(map[string]any{"requested_by": requestedBy})
		if _, err := s.store.MarkStopping(ctx, runID, payload); err != nil {
			// Reaping must remain possible even when the local journal is unhealthy.
			// The final stopped event is retried by finish before releasing this run.
			log.Printf("[conversation] stop persistence pending run=%s: %v", runID, err)
		}
	}
	if err := active.adapter.Stop(ctx, handle); err != nil {
		return fmt.Errorf("stop provider process group: %w", err)
	}
	return nil
}

// Revoke permanently stops accepting new executions for this process lifecycle
// and terminates any active runs.
func (s *Supervisor) Revoke(ctx context.Context) error {
	s.mu.Lock()
	s.revoked = true
	s.mu.Unlock()
	return s.Shutdown(ctx)
}

func (s *Supervisor) Revoked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revoked
}

func (s *Supervisor) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	runIDs := make([]string, 0, len(s.active))
	for runID := range s.active {
		runIDs = append(runIDs, runID)
	}
	s.mu.Unlock()
	var firstErr error
	for _, runID := range runIDs {
		if err := s.Stop(ctx, runID, "gateway_shutdown"); err != nil && !errors.Is(err, ErrRunNotActive) && firstErr == nil {
			firstErr = err
		}
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.Lock()
		remaining := len(s.active)
		s.mu.Unlock()
		if remaining == 0 {
			return firstErr
		}
		select {
		case <-ctx.Done():
			if firstErr != nil {
				return firstErr
			}
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

type storeSink struct {
	store *store.Store
	runID string
}

func (s *storeSink) Emit(ctx context.Context, event provider.SinkEvent) error {
	if event.Name == protocol.EventProviderSessionUpdated {
		var data struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(event.Data, &data); err != nil {
			return err
		}
		if err := s.store.UpdateProviderSession(ctx, s.runID, data.SessionID); err != nil {
			return err
		}
	}
	_, err := s.store.AppendEvent(ctx, s.runID, event.EventType, event.Name, event.Data, event.EmittedAt)
	return err
}

func (s *Supervisor) PendingApprovals(runID string) []provider.ApprovalRequest {
	return s.approvals.Pending(runID)
}
func (s *Supervisor) DecideApproval(runID, id string, allow bool) error {
	return s.approvals.Decide(runID, id, allow)
}

func (s *Supervisor) DecideInteraction(runID, id string, response provider.InteractionResponse) error {
	return s.approvals.DecideInteraction(runID, id, response)
}
