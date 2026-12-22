package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
)

type fakeMulticaStatusWebhookService struct {
	result logic.MulticaStatusWebhookResult
	err    error
	token  string
	req    logic.MulticaStatusWebhookRequest
}

func (f *fakeMulticaStatusWebhookService) UpdateStatusFromWebhook(_ context.Context, token string, req logic.MulticaStatusWebhookRequest) (logic.MulticaStatusWebhookResult, error) {
	f.token = token
	f.req = req
	return f.result, f.err
}

func TestMulticaStatusWebhookHandlerDoesNotRequireLoginSession(t *testing.T) {
	for _, targetID := range []string{"work-item-1", "mission-1"} {
		t.Run(targetID, func(t *testing.T) {
			service := &fakeMulticaStatusWebhookService{result: logic.MulticaStatusWebhookResult{WorkItemID: targetID, Status: "completed", Changed: true}}
			req := httptest.NewRequest(http.MethodPost, "/internal/v1/integrations/multica/webhooks/issue-status", strings.NewReader(`{"workspace":"workspace-1","identifier":"MUL-1583","status":"done"}`))
			req.Header.Set("Authorization", "Bearer managed-secret")
			rec := httptest.NewRecorder()

			multicaStatusWebhookHTTPHandler(service).ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if service.token != "managed-secret" || service.req.Workspace != "workspace-1" || service.req.Identifier != "MUL-1583" || service.req.Status != "done" {
				t.Fatalf("token=%q request=%+v", service.token, service.req)
			}
			var body struct {
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Data) != 3 || body.Data["work_item_id"] != targetID || body.Data["status"] != "completed" || body.Data["changed"] != true {
				t.Fatalf("body=%s", rec.Body.String())
			}
		})
	}
}

func TestMulticaStatusWebhookHandlerRequiresBearerCredential(t *testing.T) {
	service := &fakeMulticaStatusWebhookService{}
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/integrations/multica/webhooks/issue-status", strings.NewReader(`{"workspace":"workspace-1","identifier":"MUL-1","status":"done"}`))
	rec := httptest.NewRecorder()

	multicaStatusWebhookHTTPHandler(service).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized || service.req.Identifier != "" {
		t.Fatalf("status=%d body=%s request=%+v", rec.Code, rec.Body.String(), service.req)
	}
}

func TestMulticaStatusWebhookHandlerMapsBindingCredentialMismatch(t *testing.T) {
	service := &fakeMulticaStatusWebhookService{err: logic.ErrMulticaWebhookForbidden}
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/integrations/multica/webhooks/issue-status", strings.NewReader(`{"workspace":"workspace-1","identifier":"MUL-1","status":"done"}`))
	req.Header.Set("Authorization", "Bearer managed-secret")
	rec := httptest.NewRecorder()

	multicaStatusWebhookHTTPHandler(service).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "MULTICA_WEBHOOK_FORBIDDEN") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestMulticaStatusWebhookHandlerMapsInvalidCredential(t *testing.T) {
	service := &fakeMulticaStatusWebhookService{err: logic.ErrMulticaMCPUnauthorized}
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/integrations/multica/webhooks/issue-status", strings.NewReader(`{"workspace":"workspace-1","identifier":"MUL-1","status":"done"}`))
	req.Header.Set("Authorization", "Bearer bad-secret")
	rec := httptest.NewRecorder()

	multicaStatusWebhookHTTPHandler(service).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "MULTICA_WEBHOOK_UNAUTHORIZED") {
		t.Fatalf("status=%d body=%s err=%v", rec.Code, rec.Body.String(), errors.Unwrap(service.err))
	}
}
