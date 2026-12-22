package middleware

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"

	"github.com/zeromicro/go-zero/rest"
)

var agentMCPReadPostPaths = map[string]struct{}{
	"/api/agent/iteration-calendars:preview":    {},
	"/api/agent/feedbacks:search":               {},
	"/api/agent/releases:query":                 {},
	"/api/agent/workload:query":                 {},
	"/api/agent/missions:search":                {},
	"/api/agent/query-views:search":             {},
	"/api/agent/audit-logs:search":              {},
	"/api/agent/bug-enums:search":               {},
	"/api/agent/bugs/remind-candidates:search":  {},
	"/api/agent/bugs:search":                    {},
	"/api/agent/businesses:search":              {},
	"/api/agent/context/v1/browse":              {},
	"/api/agent/context/v1/read":                {},
	"/api/agent/context/v2/search":              {},
	"/api/agent/context/v2/read":                {},
	"/api/agent/entities:resolve":               {},
	"/api/agent/projects:search":                {},
	"/api/agent/requirement-nodes:search":       {},
	"/api/agent/requirements:search":            {},
	"/api/agent/spaces:search":                  {},
	"/api/agent/templates:search":               {},
	"/api/agent/users:search":                   {},
	"/api/agent/work-items:search":              {},
	"/api/agent/iterations:search":              {},
	"/api/agent/requirement-artifacts:search":   {},
	"/api/agent/lark-document-blocks:search":    {},
	"/api/agent/lark-spreadsheet-sheets:search": {},
	"/api/agent/lark-spreadsheet-values:search": {},
	"/api/agent/lark-bitable-records:search":    {},
	"/api/agent/lark-wiki-nodes:get":            {},
}

// NewAgentMCPAPICredentialScopeMiddleware keeps API credential authorization
// authoritative in the backend. MCP tool filtering remains discovery-only UX.
func NewAgentMCPAPICredentialScopeMiddleware() rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			authState, _ := r.Context().Value(ctxkey.AgentMCPAuthKey).(ctxkey.AgentMCPAuth)
			if authState.AuthMode != agentcredential.AuthModeAPICredential {
				next(w, r)
				return
			}
			if agentcredential.HasBugReadScope(authState.Scopes) {
				if agentcredential.IsBugReadOnly(authState.Scopes) && isAgentBugReadRoute(r.Method, r.URL.Path) {
					next(w, r.WithContext(ctxkey.WithAgentBugReadAll(r.Context())))
					return
				}
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "PERMISSION_DENIED", "bug read credential does not allow this operation")
				return
			}

			required := requiredAgentCredentialScope(r.Method, r.URL.Path)
			if agentCredentialHasScope(authState.Scopes, required) {
				next(w, r)
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(
				w,
				r,
				http.StatusForbidden,
				"PERMISSION_DENIED",
				"api credential scope does not allow this operation",
			)
		}
	}
}

func isAgentBugReadRoute(method, path string) bool {
	if method == http.MethodPost && path == "/api/agent/bugs:search" {
		return true
	}
	if method == http.MethodGet {
		id, ok := strings.CutPrefix(path, "/api/agent/bugs/")
		return ok && id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/:%\\")
	}
	return false
}

func requiredAgentCredentialScope(method, path string) string {
	if method == http.MethodGet || method == http.MethodHead {
		return agentcredential.ScopeCodriveRead
	}
	if method == http.MethodPost {
		if _, ok := agentMCPReadPostPaths[path]; ok {
			return agentcredential.ScopeCodriveRead
		}
		if id, ok := strings.CutPrefix(path, "/api/agent/query-views/"); ok {
			if id, ok = strings.CutSuffix(id, ":run"); ok && id != "" && !strings.ContainsAny(id, "/:") {
				return agentcredential.ScopeCodriveRead
			}
		}
	}
	// Unknown and mutating routes fail closed as write operations.
	return agentcredential.ScopeCodriveWrite
}

func agentCredentialHasScope(scopes []string, required string) bool {
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope == required || (required == agentcredential.ScopeCodriveRead && scope == agentcredential.ScopeCodriveWrite) {
			return true
		}
	}
	return false
}
