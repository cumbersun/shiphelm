package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAcceptanceManagementHTTPTrustBoundary(t *testing.T) {
	pmo := "11111111-1111-4111-8111-111111111111"
	service := &svc.ServiceContext{Config: config.Config{ProductAcceptanceReview: config.ProductAcceptanceReviewConf{PMOUserID: pmo}}}
	request := func(handler http.HandlerFunc, method, body, user string, admin bool) *httptest.ResponseRecorder {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": admin, "is_space_admin": true})
		r := pathvar.WithVars(httptest.NewRequest(method, "/api/product-acceptance-review/diagnostics", strings.NewReader(body)).WithContext(ctx), map[string]string{"selectionId": "22222222-2222-4222-8222-222222222222"})
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	for _, tt := range []struct {
		h      http.HandlerFunc
		method string
	}{
		{ListAcceptanceDiagnosticsHandler(service), http.MethodGet},
		{CreateManualAcceptanceReviewHandler(service), http.MethodPost},
		{OverrideAcceptanceAssigneeHandler(service), http.MethodPut},
	} {
		w := request(tt.h, tt.method, `{"canManage":true,"actorId":"`+pmo+`","reason":"spoof"}`, "33333333-3333-4333-8333-333333333333", false)
		if w.Code != http.StatusForbidden {
			t.Fatalf("untrusted body/space admin reached private store: %d %s", w.Code, w.Body.String())
		}
	}
	for _, tt := range []struct {
		user     string
		admin    bool
		expected string
	}{{pmo, false, `"canManage":false`}, {"33333333-3333-4333-8333-333333333333", false, `"canManage":false`}, {"33333333-3333-4333-8333-333333333333", true, `"canManage":true`}} {
		w := request(GetAcceptanceCapabilitiesHandler(service), http.MethodGet, "", tt.user, tt.admin)
		if w.Code != 200 || !strings.Contains(w.Body.String(), tt.expected) || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("capabilities %d %s", w.Code, w.Body.String())
		}
	}
	if w := request(GetAcceptanceCapabilitiesHandler(service), http.MethodGet, "", "", true); w.Code != 403 {
		t.Fatalf("anonymous admin context accepted: %d", w.Code)
	}
}

func TestAcceptanceReviewerSearchRejectsUntrustedManager(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/product-acceptance-review/reviewers?keyword=owner", nil)
	r = r.WithContext(context.WithValue(context.Background(), ctxkey.UserIDKey, "33333333-3333-4333-8333-333333333333"))
	w := httptest.NewRecorder()
	ListAcceptanceReviewersHandler(&svc.ServiceContext{})(w, r)
	if w.Code != 403 {
		t.Fatalf("reviewer directory exposed %d", w.Code)
	}
}
