package handler

import (
	"net/http"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func TestWorkflowConfigurationOnlyRoutes(t *testing.T) {
	server := rest.MustNewServer(rest.RestConf{})
	RegisterOuterRoutes(server, &svc.ServiceContext{ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}})
	routes := server.Routes()
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/agents/:id/field-bindings"},
		{http.MethodPut, "/api/agents/:id/field-bindings"},
		{http.MethodGet, "/api/field-proposals"},
		{http.MethodPost, "/api/field-proposals/:id/adopt"},
		{http.MethodPost, "/api/field-proposals/:id/dismiss"},
	} {
		t.Run("removed "+route.method+" "+route.path, func(t *testing.T) {
			if hasRegisteredRoute(routes, route.method, route.path) {
				t.Fatal("field execution endpoint remains registered")
			}
		})
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/workflows/form-fields"},
		{http.MethodPost, "/api/workflows/output-contract:validate"},
		{http.MethodPost, "/api/workflows"},
		{http.MethodPut, "/api/workflows/:id"},
		{http.MethodPost, "/api/workflows/:id/publish"},
		{http.MethodPatch, "/api/requirements/:id"},
		{http.MethodPut, "/api/requirements/:id/tags"},
	} {
		t.Run("retained "+route.method+" "+route.path, func(t *testing.T) {
			if !hasRegisteredRoute(routes, route.method, route.path) {
				t.Fatal("configuration or ordinary requirement save endpoint is missing")
			}
		})
	}
}
