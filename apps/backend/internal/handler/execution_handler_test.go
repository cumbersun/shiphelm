/**
 * @file apps/backend/internal/handler/execution_handler_test.go
 * @module backend/execution-http
 * @description TDD 验证 Execution HTTP 使用认证用户、201 消息响应和稳定错误码。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

type executionServiceFake struct {
	gotCreate  localconversation.CreateConversationInput
	gotUser    string
	err        error
	archiveErr error
}

func TestExecutionGatewayFailuresHaveActionableMessages(t *testing.T) {
	for _, tc := range []struct {
		err           error
		code, message string
	}{
		{localconversation.ErrGatewayBindingExpired, "conversation_gateway_binding_expired", "绑定已失效"},
		{localconversation.ErrGatewayOffline, "gateway_offline", "当前离线"},
		{localconversation.ErrProviderUnavailable, "provider_unavailable", "执行工具尚不可用"},
	} {
		for _, first := range []bool{false, true} {
			service := &executionServiceFake{err: tc.err}
			body := `{"content":"continue","initial_content":"continue","client_request_id":"00000000-0000-0000-0000-000000000031"}`
			req := httptest.NewRequest(http.MethodPost, "/api/execution/conversations", strings.NewReader(body))
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
			rec := httptest.NewRecorder()
			if first {
				NewExecutionHandler(service).CreateConversation(rec, req)
			} else {
				NewExecutionHandler(service).PostMessage(rec, req)
			}
			if rec.Code != 409 || !strings.Contains(rec.Body.String(), tc.code) || !strings.Contains(rec.Body.String(), tc.message) {
				t.Fatalf("first=%v response=%s", first, rec.Body.String())
			}
		}
	}
}

func (f *executionServiceFake) CreateMessageRun(_ context.Context, input localconversation.CreateMessageRunInput) (localconversation.Message, localconversation.Run, error) {
	f.gotUser = input.UserID
	return localconversation.Message{ID: "message-1", Role: "user", Content: input.Content}, localconversation.Run{ID: "run-1", Status: localconversation.RunQueued, Provider: "codex"}, f.err
}

func (f *executionServiceFake) CreateConversation(_ context.Context, input localconversation.CreateConversationInput) (localconversation.Conversation, error) {
	f.gotCreate = input
	f.gotUser = input.UserID
	return localconversation.Conversation{ID: "conversation-1", UserID: input.UserID, Status: "active"}, f.err
}

func TestFirstSendForwardsContentAndIdempotencyKey(t *testing.T) {
	service := &executionServiceFake{}
	req := httptest.NewRequest(http.MethodPost, "/api/execution/conversations", strings.NewReader(`{"initial_content":"hello","client_request_id":"00000000-0000-0000-0000-000000000031","work_item_id":"task"}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
	rec := httptest.NewRecorder()
	NewExecutionHandler(service).CreateConversation(rec, req)
	if rec.Code != http.StatusCreated || service.gotCreate.InitialContent == nil || *service.gotCreate.InitialContent != "hello" || service.gotCreate.ClientRequestID != "00000000-0000-0000-0000-000000000031" || service.gotCreate.UserID != "owner" {
		t.Fatalf("first send contract: status=%d input=%+v", rec.Code, service.gotCreate)
	}
}
func (f *executionServiceFake) ListConversations(context.Context, string, string, int, int) ([]localconversation.Conversation, error) {
	return []localconversation.Conversation{{ID: "conversation-1"}}, f.err
}
func (f *executionServiceFake) GetConversation(context.Context, string, string) (localconversation.Conversation, error) {
	return localconversation.Conversation{ID: "conversation-1"}, f.err
}
func (f *executionServiceFake) PatchConversation(context.Context, string, string, localconversation.ConversationPatch) (localconversation.Conversation, error) {
	return localconversation.Conversation{ID: "conversation-1", Title: "updated"}, f.err
}
func (f *executionServiceFake) SetConversationArchived(context.Context, string, string, bool) error {
	if f.archiveErr != nil {
		return f.archiveErr
	}
	return f.err
}
func (f *executionServiceFake) ListMessages(context.Context, string, string, int, int) ([]localconversation.Message, error) {
	return []localconversation.Message{{ID: "message-1"}}, f.err
}
func (f *executionServiceFake) ListRuns(context.Context, string, string, int, int) ([]localconversation.Run, error) {
	return []localconversation.Run{{ID: "run-1"}}, f.err
}
func (f *executionServiceFake) GetRun(context.Context, string, string) (localconversation.Run, error) {
	return localconversation.Run{ID: "run-1"}, f.err
}
func (f *executionServiceFake) ListEvents(context.Context, string, string, int64, int) ([]localconversation.StoredEvent, error) {
	return []localconversation.StoredEvent{{RunID: "run-1", Seq: 1, EmittedAt: time.Now().UTC()}}, f.err
}
func (f *executionServiceFake) CancelRun(context.Context, string, string) error { return f.err }

func TestPostExecutionMessageUsesAuthenticatedUser(t *testing.T) {
	service := &executionServiceFake{}
	handler := NewExecutionHandler(service)
	req := httptest.NewRequest(http.MethodPost, "/api/execution/conversations/conversation-1/messages", strings.NewReader(`{"client_request_id":"11111111-1111-1111-1111-111111111111","content":"hello"}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	req = pathvar.WithVars(req, map[string]string{"conversation_id": "conversation-1"})
	rec := httptest.NewRecorder()

	handler.PostMessage(rec, req)
	if rec.Code != http.StatusCreated || service.gotUser != "user-1" {
		t.Fatalf("status=%d user=%q body=%s", rec.Code, service.gotUser, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"queued"`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestPostExecutionMessageRejectsMissingUser(t *testing.T) {
	handler := NewExecutionHandler(&executionServiceFake{})
	req := httptest.NewRequest(http.MethodPost, "/api/execution/conversations/conversation-1/messages", strings.NewReader(`{"client_request_id":"11111111-1111-1111-1111-111111111111","content":"hello"}`))
	req = pathvar.WithVars(req, map[string]string{"conversation_id": "conversation-1"})
	rec := httptest.NewRecorder()
	handler.PostMessage(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"error_code":"unauthorized"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestExecutionResourcesUseSnakeCaseJSON(t *testing.T) {
	workspaceRef := "workspace-1"
	encoded, err := json.Marshal(struct {
		Conversation localconversation.Conversation `json:"conversation"`
		Event        localconversation.StoredEvent  `json:"event"`
	}{
		Conversation: localconversation.Conversation{WorkspaceRef: &workspaceRef, StateVersion: 3},
		Event:        localconversation.StoredEvent{RunID: "run-1", ExecutionBootID: "boot-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	for _, field := range []string{`"workspace_ref"`, `"state_version"`, `"run_id"`, `"execution_boot_id"`} {
		if !strings.Contains(body, field) {
			t.Fatalf("missing %s in %s", field, body)
		}
	}
	for _, field := range []string{"WorkspaceRef", "StateVersion", "RunID", "ExecutionBootID"} {
		if strings.Contains(body, field) {
			t.Fatalf("unexpected Go field %s in %s", field, body)
		}
	}
}

func TestExecutionResourceHandlersExposeExpectedSuccessStatuses(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		body       string
		vars       map[string]string
		wantStatus int
		invoke     func(*ExecutionHandler, http.ResponseWriter, *http.Request)
	}{
		{"create conversation", http.MethodPost, `{"title":"title"}`, nil, http.StatusCreated, (*ExecutionHandler).CreateConversation},
		{"invalid initial message", http.MethodPost, `{"initial_content":" ","client_request_id":"bad"}`, nil, http.StatusBadRequest, (*ExecutionHandler).CreateConversation},
		{"list conversations", http.MethodGet, "", nil, http.StatusOK, (*ExecutionHandler).ListConversations},
		{"get conversation", http.MethodGet, "", map[string]string{"conversation_id": "conversation-1"}, http.StatusOK, (*ExecutionHandler).GetConversation},
		{"patch conversation", http.MethodPatch, `{"title":"updated"}`, map[string]string{"conversation_id": "conversation-1"}, http.StatusOK, (*ExecutionHandler).PatchConversation},
		{"archive conversation", http.MethodPost, "", map[string]string{"conversation_id": "conversation-1"}, http.StatusOK, func(h *ExecutionHandler, w http.ResponseWriter, r *http.Request) { h.SetArchived(true)(w, r) }},
		{"restore conversation", http.MethodPost, "", map[string]string{"conversation_id": "conversation-1"}, http.StatusOK, func(h *ExecutionHandler, w http.ResponseWriter, r *http.Request) { h.SetArchived(false)(w, r) }},
		{"list messages", http.MethodGet, "", map[string]string{"conversation_id": "conversation-1"}, http.StatusOK, (*ExecutionHandler).ListMessages},
		{"list runs", http.MethodGet, "", map[string]string{"conversation_id": "conversation-1"}, http.StatusOK, (*ExecutionHandler).ListRuns},
		{"get run", http.MethodGet, "", map[string]string{"run_id": "run-1"}, http.StatusOK, (*ExecutionHandler).GetRun},
		{"list events", http.MethodGet, "", map[string]string{"run_id": "run-1"}, http.StatusOK, (*ExecutionHandler).ListEvents},
		{"cancel run", http.MethodPost, "", map[string]string{"run_id": "run-1"}, http.StatusOK, (*ExecutionHandler).CancelRun},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &executionServiceFake{}
			handler := NewExecutionHandler(service)
			req := httptest.NewRequest(tt.method, "/api/execution/test", strings.NewReader(tt.body))
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
			if tt.vars != nil {
				req = pathvar.WithVars(req, tt.vars)
			}
			rec := httptest.NewRecorder()
			tt.invoke(handler, rec, req)
			if tt.name == "create conversation" && strings.Contains(rec.Body.String(), `"space_id"`) {
				t.Fatalf("removed space field returned: %s", rec.Body.String())
			}
			if rec.Code != tt.wantStatus || !strings.Contains(rec.Body.String(), `"code":`+strconv.Itoa(tt.wantStatus)) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestExecutionResourceHandlersKeepStableErrors(t *testing.T) {
	t.Run("archive conflict", func(t *testing.T) {
		service := &executionServiceFake{archiveErr: localconversation.ErrConversationHasActiveRun}
		handler := NewExecutionHandler(service)
		req := httptest.NewRequest(http.MethodPost, "/archive", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		req = pathvar.WithVars(req, map[string]string{"conversation_id": "conversation-1"})
		rec := httptest.NewRecorder()
		handler.SetArchived(true)(rec, req)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error_code":"conversation_has_active_run"`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
	t.Run("get run not found", func(t *testing.T) {
		service := &executionServiceFake{err: errors.New("missing")}
		handler := NewExecutionHandler(service)
		req := httptest.NewRequest(http.MethodGet, "/run", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		req = pathvar.WithVars(req, map[string]string{"run_id": "missing"})
		rec := httptest.NewRecorder()
		handler.GetRun(rec, req)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"error_code":"run_not_found"`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}

type queueServiceFake struct {
	executionServiceFake
	paused   bool
	run      localconversation.Run
	edited   string
	version  int64
	prepared localconversation.PreparedRequestContext
}

func (f *queueServiceFake) GetConversation(context.Context, string, string) (localconversation.Conversation, error) {
	task := "task"
	return localconversation.Conversation{ID: "c", WorkItemID: &task, QueuePaused: f.paused}, nil
}
func (f *queueServiceFake) GetRun(context.Context, string, string) (localconversation.Run, error) {
	return f.run, nil
}
func (f *queueServiceFake) SetQueuePaused(_ context.Context, user, id string, paused bool) (localconversation.Conversation, error) {
	f.gotUser = user
	f.paused = paused
	return localconversation.Conversation{ID: id}, nil
}
func (f *queueServiceFake) EditQueuedRun(_ context.Context, user, id string, v int64, content string, p localconversation.PreparedRequestContext) error {
	f.gotUser = user
	f.version = v
	f.edited = content
	f.prepared = p
	return nil
}
func TestExecutionQueueAndMaterialsContract(t *testing.T) {
	fake := &queueServiceFake{run: localconversation.Run{ID: "r", ConversationID: "c", Status: "queued", StateVersion: 4}}
	h := NewExecutionHandler(fake)
	h.materialsLoader = func(_ *http.Request, user, task, id string) ([]localconversation.Material, error) {
		if user != "owner" || task != "task" {
			t.Fatal("untrusted scope", user, task)
		}
		return []localconversation.Material{{ID: "task:t", Name: "Task", Content: "server body", Version: "v1"}}, nil
	}
	call := func(method, body string, handler http.HandlerFunc, vars map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "owner"))
		r = pathvar.WithVars(r, vars)
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	w := call("PATCH", `{"paused":true}`, h.Queue, map[string]string{"conversation_id": "c"})
	if w.Code != 200 || !fake.paused || !strings.Contains(w.Body.String(), `"paused":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	body := `{"state_version":4,"content":"edited","material_ids":["task:t"],"prompt_snapshot":"forged"}`
	w = call("PATCH", body, h.EditQueuedRun, map[string]string{"run_id": "r"})
	if w.Code != 200 || fake.edited != "edited" || !strings.Contains(fake.prepared.Prompt, "server body") || strings.Contains(fake.prepared.Prompt, "forged") {
		t.Fatal(w.Code, w.Body.String(), fake.prepared)
	}
	fake.edited = ""
	fake.run.Status = "running"
	w = call("PATCH", body, h.EditQueuedRun, map[string]string{"run_id": "r"})
	if w.Code != 409 || fake.edited != "" {
		t.Fatal("late edit allowed", w.Code)
	}
	fake.run.Status = "queued"
	h.materialsLoader = func(*http.Request, string, string, string) ([]localconversation.Material, error) {
		return nil, errors.New("forbidden")
	}
	w = call("PATCH", body, h.EditQueuedRun, map[string]string{"run_id": "r"})
	if w.Code != 400 || fake.edited != "" {
		t.Fatal("unreadable material allowed", w.Code)
	}
}
