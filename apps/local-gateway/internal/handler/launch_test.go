package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/executor"
	"gateai_aicp/apps/local-gateway/pkg/types"
)

type fakeLaunchPipeline struct {
	release      chan struct{}
	focusErr     error
	promptErr    error
	executeCalls atomic.Int32
	focusCalls   atomic.Int32
	promptCalls  atomic.Int32
	promptCfg    executor.LaunchConfig
}

func (f *fakeLaunchPipeline) Execute(context.Context, executor.LaunchConfig) error {
	f.executeCalls.Add(1)
	if f.release != nil {
		<-f.release
	}
	return nil
}

func (f *fakeLaunchPipeline) FocusSession(context.Context, string, string) error {
	f.focusCalls.Add(1)
	return f.focusErr
}

func (f *fakeLaunchPipeline) PromptSession(_ context.Context, cfg executor.LaunchConfig) error {
	f.promptCfg = cfg
	f.promptCalls.Add(1)
	return f.promptErr
}

func (f *fakeLaunchPipeline) GetProgress(string) *executor.TaskStatus { return nil }

func launchRequest(t *testing.T, h *LaunchHandler, taskID, platform string) types.LaunchData {
	return launchRequestWithAction(t, h, taskID, platform, "")
}

func launchRequestWithAction(t *testing.T, h *LaunchHandler, taskID, platform, sessionAction string) types.LaunchData {
	return launchRequestWithSessionSource(t, h, taskID, platform, sessionAction, "")
}

func launchRequestWithSessionSource(t *testing.T, h *LaunchHandler, taskID, platform, sessionAction, sessionTaskID string) types.LaunchData {
	t.Helper()
	body, err := json.Marshal(types.LaunchRequest{
		TaskID:        taskID,
		Platform:      platform,
		Prompt:        "task prompt",
		SessionAction: sessionAction,
		SessionTaskID: sessionTaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/launch", bytes.NewReader(body))
	req.Header.Set("X-User-Id", "user-1")
	recorder := httptest.NewRecorder()
	h.HandleLaunch(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data types.LaunchData `json:"data"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	return response.Data
}

func TestLaunchHandlerCreatesNewExecutionTaskFromExistingCodexSession(t *testing.T) {
	oldTaskID := "test-session-source-old"
	newTaskID := "test-session-source-new"
	platform := "codex-gui"
	for _, taskID := range []string{oldTaskID, newTaskID} {
		executor.TaskSessions.Release(taskID, platform)
	}
	t.Cleanup(func() {
		for _, taskID := range []string{oldTaskID, newTaskID} {
			executor.TaskSessions.Release(taskID, platform)
		}
	})
	if _, reserved := executor.TaskSessions.Reserve(oldTaskID, platform); !reserved {
		t.Fatal("source session should be reserved")
	}
	executor.TaskSessions.SetSessionID(oldTaskID, platform, "thread-source")
	executor.TaskSessions.SetPrompt(oldTaskID, platform, "first complete prompt")
	executor.TaskSessions.MarkAvailable(oldTaskID, platform)

	pipeline := &fakeLaunchPipeline{}
	h := &LaunchHandler{Pipeline: pipeline}
	got := launchRequestWithSessionSource(t, h, newTaskID, platform, "continue", oldTaskID)
	if got.Action != "launching" {
		t.Fatalf("action = %q, want launching", got.Action)
	}
	deadline := time.Now().Add(time.Second)
	for pipeline.promptCalls.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("prompt calls = %d, want 1", pipeline.promptCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if calls := pipeline.executeCalls.Load(); calls != 0 {
		t.Fatalf("execute calls = %d, want 0", calls)
	}
	if pipeline.promptCfg.TaskID != newTaskID || pipeline.promptCfg.SessionTaskID != oldTaskID {
		t.Fatalf("continuation cfg = %#v", pipeline.promptCfg)
	}
	waitForSessionState(t, newTaskID, platform, executor.SessionAvailable)
	binding, ok := executor.TaskSessions.Get(newTaskID, platform)
	if !ok || binding.SessionID != "thread-source" || binding.State != executor.SessionAvailable {
		t.Fatalf("new task binding = (%+v, %v)", binding, ok)
	}
}

func TestLaunchHandlerContinuesExistingCodexTaskSession(t *testing.T) {
	taskID := "test-session-reuse"
	platform := "codex-gui"
	executor.TaskSessions.Release(taskID, platform)
	t.Cleanup(func() { executor.TaskSessions.Release(taskID, platform) })

	pipeline := &fakeLaunchPipeline{release: make(chan struct{})}
	h := &LaunchHandler{Pipeline: pipeline}

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("first action = %q, want launched", got.Action)
	}
	if got := launchRequest(t, h, taskID, platform); got.Action != "launching" {
		t.Fatalf("duplicate action = %q, want launching", got.Action)
	}
	startDeadline := time.Now().Add(time.Second)
	for pipeline.executeCalls.Load() != 1 {
		if time.Now().After(startDeadline) {
			t.Fatalf("execute calls = %d, want 1", pipeline.executeCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}

	close(pipeline.release)
	deadline := time.Now().Add(time.Second)
	for {
		binding, ok := executor.TaskSessions.Get(taskID, platform)
		if ok && binding.State == executor.SessionAvailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("session did not become available")
		}
		time.Sleep(time.Millisecond)
	}

	if got := launchRequestWithAction(t, h, taskID, platform, "continue"); got.Action != "continued" {
		t.Fatalf("available action = %q, want continued", got.Action)
	}
	if calls := pipeline.executeCalls.Load(); calls != 1 {
		t.Fatalf("execute calls after continuation = %d, want 1", calls)
	}
	if calls := pipeline.promptCalls.Load(); calls != 1 {
		t.Fatalf("prompt calls = %d, want 1", calls)
	}
	if calls := pipeline.focusCalls.Load(); calls != 0 {
		t.Fatalf("focus calls = %d, want 0", calls)
	}
	if pipeline.promptCfg.TaskID != taskID || pipeline.promptCfg.Prompt != "task prompt" {
		t.Fatalf("continuation cfg = %#v", pipeline.promptCfg)
	}
}

func TestLaunchHandlerFocusesActiveTaskWithoutPrompting(t *testing.T) {
	taskID := "test-session-focus"
	platform := "codex-gui"
	executor.TaskSessions.Release(taskID, platform)
	t.Cleanup(func() { executor.TaskSessions.Release(taskID, platform) })

	pipeline := &fakeLaunchPipeline{}
	h := &LaunchHandler{Pipeline: pipeline}

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("first action = %q, want launched", got.Action)
	}
	waitForSessionState(t, taskID, platform, executor.SessionAvailable)

	if got := launchRequestWithAction(t, h, taskID, platform, "focus"); got.Action != "focused" {
		t.Fatalf("focus action = %q, want focused", got.Action)
	}
	if calls := pipeline.executeCalls.Load(); calls != 1 {
		t.Fatalf("execute calls = %d, want 1", calls)
	}
	if calls := pipeline.focusCalls.Load(); calls != 1 {
		t.Fatalf("focus calls = %d, want 1", calls)
	}
	if calls := pipeline.promptCalls.Load(); calls != 0 {
		t.Fatalf("prompt calls = %d, want 0", calls)
	}
}

func TestLaunchHandlerFocusesWhileFirstLaunchIsStillResolvingSession(t *testing.T) {
	taskID := "test-session-focus-while-launching"
	platform := "codex-gui"
	executor.TaskSessions.Release(taskID, platform)
	t.Cleanup(func() { executor.TaskSessions.Release(taskID, platform) })

	pipeline := &fakeLaunchPipeline{release: make(chan struct{})}
	h := &LaunchHandler{Pipeline: pipeline}

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("first action = %q, want launched", got.Action)
	}
	if got := launchRequestWithAction(t, h, taskID, platform, "focus"); got.Action != "focused" {
		t.Fatalf("focus action = %q, want focused", got.Action)
	}
	if calls := pipeline.focusCalls.Load(); calls != 1 {
		t.Fatalf("focus calls = %d, want 1", calls)
	}
	if calls := pipeline.promptCalls.Load(); calls != 0 {
		t.Fatalf("prompt calls = %d, want 0", calls)
	}

	close(pipeline.release)
	waitForSessionState(t, taskID, platform, executor.SessionAvailable)
}

func TestLaunchHandlerFallsBackToFreshExecutionWhenCodexSessionIsMissing(t *testing.T) {
	taskID := "test-session-missing"
	platform := "codex-gui"
	executor.TaskSessions.Release(taskID, platform)
	t.Cleanup(func() { executor.TaskSessions.Release(taskID, platform) })

	pipeline := &fakeLaunchPipeline{promptErr: errors.New("session not found")}
	h := &LaunchHandler{Pipeline: pipeline}

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("first action = %q, want launched", got.Action)
	}
	waitForSessionState(t, taskID, platform, executor.SessionAvailable)

	if got := launchRequestWithAction(t, h, taskID, platform, "continue"); got.Action != "launched" {
		t.Fatalf("fallback action = %q, want launched", got.Action)
	}
	deadline := time.Now().Add(time.Second)
	for pipeline.executeCalls.Load() != 2 {
		if time.Now().After(deadline) {
			t.Fatalf("execute calls = %d, want 2", pipeline.executeCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if calls := pipeline.promptCalls.Load(); calls != 1 {
		t.Fatalf("prompt calls = %d, want 1", calls)
	}
}

func TestLaunchHandlerFallsBackToRealExecutionWhenPlatformCannotPromptSession(t *testing.T) {
	oldTaskID := "test-claude-source-old"
	newTaskID := "test-claude-source-new"
	platform := "claude-gui"
	for _, taskID := range []string{oldTaskID, newTaskID} {
		executor.TaskSessions.Release(taskID, platform)
	}
	t.Cleanup(func() {
		for _, taskID := range []string{oldTaskID, newTaskID} {
			executor.TaskSessions.Release(taskID, platform)
		}
	})
	if _, reserved := executor.TaskSessions.Reserve(oldTaskID, platform); !reserved {
		t.Fatal("source session should be reserved")
	}
	executor.TaskSessions.SetPrompt(oldTaskID, platform, "first complete prompt")
	executor.TaskSessions.MarkAvailable(oldTaskID, platform)

	pipeline := &fakeLaunchPipeline{promptErr: errors.New("session prompting unsupported")}
	h := &LaunchHandler{Pipeline: pipeline}
	got := launchRequestWithSessionSource(t, h, newTaskID, platform, "continue", oldTaskID)
	if got.Action != "launching" {
		t.Fatalf("action = %q, want launching", got.Action)
	}
	deadline := time.Now().Add(time.Second)
	for pipeline.executeCalls.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("execute calls = %d, want 1", pipeline.executeCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if calls := pipeline.focusCalls.Load(); calls != 0 {
		t.Fatalf("focus calls = %d, want 0; focus-only must not masquerade as execution", calls)
	}
}

func TestLaunchHandlerRestartsWhenBoundSessionIsUnavailable(t *testing.T) {
	taskID := "test-session-restart"
	platform := "claude-gui"
	executor.TaskSessions.Release(taskID, platform)
	t.Cleanup(func() { executor.TaskSessions.Release(taskID, platform) })

	pipeline := &fakeLaunchPipeline{promptErr: errors.New("session resume unsupported")}
	h := &LaunchHandler{Pipeline: pipeline}

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("first action = %q, want launched", got.Action)
	}
	waitForSessionState(t, taskID, platform, executor.SessionAvailable)

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("restart action = %q, want launched", got.Action)
	}
	deadline := time.Now().Add(time.Second)
	for pipeline.executeCalls.Load() != 2 {
		if time.Now().After(deadline) {
			t.Fatalf("execute calls = %d, want 2", pipeline.executeCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLaunchHandlerDoesNotApplySessionReuseToCursor(t *testing.T) {
	taskID := "test-cursor-no-session-reuse"
	platform := "cursor"
	executor.TaskSessions.Release(taskID, platform)
	t.Cleanup(func() { executor.TaskSessions.Release(taskID, platform) })

	pipeline := &fakeLaunchPipeline{}
	h := &LaunchHandler{Pipeline: pipeline}

	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("first action = %q, want launched", got.Action)
	}
	if got := launchRequest(t, h, taskID, platform); got.Action != "launched" {
		t.Fatalf("second action = %q, want launched", got.Action)
	}

	deadline := time.Now().Add(time.Second)
	for pipeline.executeCalls.Load() != 2 {
		if time.Now().After(deadline) {
			t.Fatalf("execute calls = %d, want 2", pipeline.executeCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if calls := pipeline.focusCalls.Load(); calls != 0 {
		t.Fatalf("focus calls = %d, want 0", calls)
	}
	if _, ok := executor.TaskSessions.Get(taskID, platform); ok {
		t.Fatal("Cursor must not create a reusable session binding")
	}
}

func TestSupportsSessionReuseOnlyForCodexAndClaude(t *testing.T) {
	for _, platform := range []string{"codex", "codex-gui", "claude", "claude-gui"} {
		if !supportsSessionReuse(platform) {
			t.Fatalf("supportsSessionReuse(%q) = false, want true", platform)
		}
	}
	for _, platform := range []string{"cursor", "cursor-gui", "unknown", ""} {
		if supportsSessionReuse(platform) {
			t.Fatalf("supportsSessionReuse(%q) = true, want false", platform)
		}
	}
}

func waitForSessionState(t *testing.T, taskID, platform, state string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		binding, ok := executor.TaskSessions.Get(taskID, platform)
		if ok && binding.State == state {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s/%s did not become %s", taskID, platform, state)
		}
		time.Sleep(time.Millisecond)
	}
}
