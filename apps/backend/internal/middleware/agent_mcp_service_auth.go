package middleware

import (
	"crypto/subtle"
	"gateai_aicp/apps/backend/internal/mcpstats"
	"github.com/google/uuid"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

const agentMCPServiceTokenHeader = "X-MCP-Service-Token"

// NewAgentMCPServiceAuthMiddleware validates the private MCP channel credential.
// User authentication remains a separate outer middleware and always runs first.
func NewAgentMCPServiceAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			expected := ""
			if svcCtx != nil {
				expected = strings.TrimSpace(svcCtx.Conf().AgentMCP.ServiceToken)
			}
			supplied := strings.TrimSpace(r.Header.Get(agentMCPServiceTokenHeader))
			// No downstream handler needs the channel credential after this check.
			// Remove it before either an authentication error or a handler can log.
			r.Header.Del(agentMCPServiceTokenHeader)
			valid := expected != "" && supplied != "" &&
				subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) == 1
			if !valid {
				lifecyclehttp.WriteErrorWithStringCode(
					w,
					r,
					http.StatusUnauthorized,
					"MCP_SERVICE_UNAUTHORIZED",
					"agent mcp service credential is invalid",
				)
				return
			}
			if id, err := uuid.Parse(r.Header.Get("X-MCP-Statistics-Call")); err == nil {
				r = r.WithContext(mcpstats.WithCall(r.Context(), id.String()))
			}
			next(w, r)
		}
	}
}
