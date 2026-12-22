package handler

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/zeromicro/go-zero/rest"
)

func TestOuterRouteMiddlewareCompositionKeepsAuditOffAgentRoutes(t *testing.T) {
	var calls []string
	trace := func(name string) rest.Middleware {
		return func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, name)
				next(w, r)
			}
		}
	}
	handler := func(http.ResponseWriter, *http.Request) {
		calls = append(calls, "handler")
	}
	combined, agentCombined := composeOuterRouteMiddlewares(
		trace("auth"), trace("agent-auth"), trace("permission"), trace("agent-permission"), trace("audit"), trace("agent-service"), trace("agent-scope"), trace("request-event"),
	)

	req := httptest.NewRequest(http.MethodPatch, "/api/requirements/req-1", nil)
	combined(handler)(httptest.NewRecorder(), req)
	if want := []string{"auth", "audit", "permission", "request-event", "handler"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("ordinary calls=%v want=%v", calls, want)
	}

	calls = nil
	req = httptest.NewRequest(http.MethodPatch, "/api/agent/requirements/req-1", nil)
	agentCombined(handler)(httptest.NewRecorder(), req)
	// REQ-3774：Agent 链补上了 requestEventMw。它一行审计都不写，只做请求捕获，
	// 与"把通用异步审计挡在 Agent 之外"这条规则不冲突——audit 依旧不在链上。
	if want := []string{"agent-auth", "agent-service", "agent-scope", "agent-permission", "request-event", "handler"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("agent calls=%v want=%v", calls, want)
	}
}
