package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestAgentAbeeTodosRejectsCallerScopeAndInvalidPagination(t *testing.T) {
	for _, query := range []string{"chat_id=oc_other", "actor=ou_other", "view=all", "limit=21", "limit=0", "limit=1&limit=2"} {
		recorder := httptest.NewRecorder()
		getAgentAbeeTodosHandler(func(context.Context, string, string, string, string, int, ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error) {
			t.Fatal("invalid query reached reader")
			return logic.AbeeTodoQueryResult{}, nil
		})(recorder, httptest.NewRequest("GET", "/api/agent/abee-todos?"+query, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("query=%s status=%d", query, recorder.Code)
		}
	}
}
func TestAgentAbeeTodosForwardsOnlyAuthenticatedContext(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/agent/abee-todos?view=mine&limit=5&cursor=opaque", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-one"))
	req.Header.Set("X-Codrive-Lark-Message-Id", "om_one")
	recorder := httptest.NewRecorder()
	getAgentAbeeTodosHandler(func(_ context.Context, user, msg, view, cursor string, limit int, options ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error) {
		if user != "user-one" || msg != "om_one" || view != "mine" || cursor != "opaque" || limit != 5 {
			t.Fatal("context not forwarded")
		}
		return logic.AbeeTodoQueryResult{Items: []logic.AbeeTodoQueryItem{}}, nil
	})(recorder, req)
	if recorder.Code != 200 {
		t.Fatalf("status=%d", recorder.Code)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{logic.ErrAbeeTodoQueryForbidden, 403}, {logic.ErrAbeeTodoQueryUnavailable, 503}, {logic.ErrAbeeTodoQueryCursorInvalid, 400}} {
		recorder = httptest.NewRecorder()
		getAgentAbeeTodosHandler(func(context.Context, string, string, string, string, int, ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error) {
			return logic.AbeeTodoQueryResult{}, tc.err
		})(recorder, req)
		if recorder.Code != tc.status {
			t.Fatalf("error %v status=%d", tc.err, recorder.Code)
		}
	}
}

func TestAgentAbeeTodosAcceptsCreationTimeFilterWithoutCallerScope(t *testing.T) {
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/agent/abee-todos?view=current_group&task_created_since=2026-11-02T15%3A00%3A00%2B08%3A00", nil)
	getAgentAbeeTodosHandler(func(_ context.Context, _, _, _, _ string, _ int, options ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error) {
		if len(options) != 1 || options[0].TaskCreatedSince.Format(time.RFC3339) != "2026-11-02T15:00:00+08:00" {
			t.Fatal("creation lower bound not forwarded", options)
		}
		return logic.AbeeTodoQueryResult{Items: []logic.AbeeTodoQueryItem{}}, nil
	})(recorder, req)
	if recorder.Code != 200 {
		t.Fatalf("valid creation-time lower bound rejected: %d", recorder.Code)
	}
}

func TestAgentAbeeTodosRejectsInvalidCreationLowerBounds(t *testing.T) {
	for _, query := range []string{"task_created_since=", "task_created_since=bad", "task_created_since=2026-11-02T15%3A00%3A00Z", "task_created_since=" + url.QueryEscape(time.Now().Add(24*time.Hour).Format(time.RFC3339)), "task_created_since=one&task_created_since=two"} {
		w := httptest.NewRecorder()
		getAgentAbeeTodosHandler(func(context.Context, string, string, string, string, int, ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error) {
			t.Error("invalid time reached reader")
			return logic.AbeeTodoQueryResult{}, nil
		})(w, httptest.NewRequest("GET", "/api/agent/abee-todos?"+query, nil))
		if w.Code != 400 {
			t.Errorf("invalid filter %s returned %d", query, w.Code)
		}
	}
}
