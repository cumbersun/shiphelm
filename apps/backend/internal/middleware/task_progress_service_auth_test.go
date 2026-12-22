package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestTaskProgressServiceAuth(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		TaskProgress: config.TaskProgressConf{ServiceToken: "service-token"},
	}}
	nextCalled := false
	handler := middleware.NewTaskProgressServiceAuthMiddleware(svcCtx)(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/internal/v1/task-progress/work-items/work-1/context", nil)
	req.Header.Set("X-Service-Token", "service-token")
	recorder := httptest.NewRecorder()
	handler(recorder, req)
	if recorder.Code != http.StatusNoContent || !nextCalled {
		t.Fatalf("status=%d next=%v", recorder.Code, nextCalled)
	}
}

func TestTaskProgressServiceAuthRejectsMissingOrWrongToken(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		TaskProgress: config.TaskProgressConf{ServiceToken: "service-token"},
	}}
	handler := middleware.NewTaskProgressServiceAuthMiddleware(svcCtx)(func(http.ResponseWriter, *http.Request) {
		t.Fatal("next handler must not be called")
	})
	for _, token := range []string{"", "wrong"} {
		req := httptest.NewRequest(http.MethodGet, "/internal/v1/task-progress/work-items/work-1/context", nil)
		req.Header.Set("X-Service-Token", token)
		recorder := httptest.NewRecorder()
		handler(recorder, req)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("token=%q status=%d", token, recorder.Code)
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != "TASK_PROGRESS_SERVICE_UNAUTHORIZED" {
			t.Fatalf("token=%q code=%q", token, body.Code)
		}
	}
}
