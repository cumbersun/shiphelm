package handler

import (
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAcceptanceAgentMissionRouteRejectsDifferentActionKind(t *testing.T) {
	for _, tt := range []struct {
		handler http.HandlerFunc
		action  string
	}{
		{SaveAgentMissionResultHandler(&svc.ServiceContext{}), "complete"},
		{ActAgentMissionHandler(&svc.ServiceContext{}), "save_result"},
	} {
		r := pathvar.WithVars(httptest.NewRequest("POST", "/api/agent/missions/id/acceptance/result", strings.NewReader(`{"arguments":{"action":"`+tt.action+`"}}`)), map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		w := httptest.NewRecorder()
		tt.handler(w, r)
		if w.Code != 400 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("cross-route action reached write: %d %s", w.Code, w.Body.String())
		}
	}
}
