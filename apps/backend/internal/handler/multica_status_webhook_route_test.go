package handler

import (
	"context"
	"net/http"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func TestMulticaStatusWebhookIsRegisteredOnlyOnInnerServer(t *testing.T) {
	outerServer := rest.MustNewServer(rest.RestConf{})
	innerServer := rest.MustNewServer(rest.RestConf{})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}}
	RegisterOuterRoutes(outerServer, svcCtx)
	RegisterInnerRoutes(innerServer, svcCtx)

	const outerPath = "/api/integrations/multica/webhooks/issue-status"
	const innerPath = "/internal/v1/integrations/multica/webhooks/issue-status"
	if hasRegisteredRoute(outerServer.Routes(), http.MethodPost, outerPath) {
		t.Fatalf("Multica status webhook must not remain on outer route %s", outerPath)
	}
	if !hasRegisteredRoute(innerServer.Routes(), http.MethodPost, innerPath) {
		t.Fatalf("Multica status webhook must be registered on inner route %s", innerPath)
	}
}

type emptyAuditRulesModel struct {
	model.AuditRulesModel
}

func (emptyAuditRulesModel) FindAllEnabled(context.Context) ([]*model.AuditRules, error) {
	return nil, nil
}

func hasRegisteredRoute(routes []rest.Route, method, path string) bool {
	for _, route := range routes {
		if route.Method == method && route.Path == path {
			return true
		}
	}
	return false
}
