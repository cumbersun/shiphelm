package handler

import (
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCosignalReleaseInnerAndOuterRoutes(t *testing.T) {
	outer := rest.MustNewServer(rest.RestConf{})
	inner := rest.MustNewServer(rest.RestConf{})
	defer outer.Stop()
	defer inner.Stop()
	sc := &svc.ServiceContext{ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}}
	RegisterOuterRoutes(outer, sc)
	RegisterInnerRoutes(inner, sc)
	for _, suffix := range []string{"latest", "download"} {
		oldPath := "/api/cosignal/releases/" + suffix
		innerPath := "/internal/v1/cosignal/releases/" + suffix
		if !hasRegisteredRoute(outer.Routes(), http.MethodGet, oldPath) {
			t.Fatalf("existing outer route removed: %s", oldPath)
		}
		route := findRoute(inner.Routes(), http.MethodGet, innerPath)
		if route == nil {
			t.Fatalf("missing inner release route: %s", innerPath)
		}
		recorder := httptest.NewRecorder()
		route.Handler(recorder, httptest.NewRequest(http.MethodGet, innerPath, nil))
		// Without release configuration this is 503, not a session/signature rejection or SSO redirect.
		if recorder.Code != 503 || recorder.Header().Get("Location") != "" {
			t.Fatalf("unexpected authentication: %d %s", recorder.Code, recorder.Body.String())
		}
	}
}
