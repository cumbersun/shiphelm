package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http/httptest"
	"testing"
)

func TestWorkflowExecutionHTTPGuards(t *testing.T) {
	for _, tc := range []struct {
		name, user, id string
		status         int
	}{
		{"anonymous", "", "11111111-1111-4111-8111-111111111111", 401},
		{"invalid path", "user", "invalid", 400},
		{"unavailable database", "user", "11111111-1111-4111-8111-111111111111", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/api/work-items/"+tc.id+"/workflow", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user))
			r = pathvar.WithVars(r, map[string]string{"id": tc.id})
			w := httptest.NewRecorder()
			WorkflowExecutionHandler(&svc.ServiceContext{}, "task")(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestWorkflowAdoptHTTPGuards(t *testing.T) {
	for _, tc := range []struct {
		user, id string
		status   int
	}{
		{"", "11111111-1111-4111-8111-111111111111", 401},
		{"user", "invalid", 400},
		{"user", "11111111-1111-4111-8111-111111111111", 503},
	} {
		r := httptest.NewRequest("POST", "/api/workflow-instances/"+tc.id+"/steps/22222222-2222-4222-8222-222222222222/form/adopt", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user))
		r = pathvar.WithVars(r, map[string]string{"id": tc.id, "stepId": "22222222-2222-4222-8222-222222222222"})
		w := httptest.NewRecorder()
		WorkflowExecutionHandler(&svc.ServiceContext{}, "adopt")(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
}
