package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/agentmcpcatalog"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// GetAgentMCPConnectionHandler 下发本环境唯一有效的 MCP 地址。
// 地址只来自配置：页面域名与 MCP 域名不同，前端按 hostname 推导过一次，
// 结果是 pre/prod 拼出的配置根本连不上。响应里不含任何 Secret。
func GetAgentMCPConnectionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireAuthenticatedUser(w, r) {
			return
		}
		baseURL := svcCtx.ConfPtr().AgentMCPPublicBaseURL()
		if baseURL == "" {
			// 不回显内部地址或堆栈：这里是登录用户可达的接口。
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable,
				"MCP_ENDPOINT_NOT_CONFIGURED", "mcp endpoint is not configured for this environment")
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.AgentMCPConnectionResponse{
			Endpoint:       baseURL + config.AgentMCPEndpointPath,
			CursorEndpoint: baseURL + config.AgentMCPCursorEndpointPath,
			Transport:      "streamable-http",
			ServerName:     "codrive",
		})
	}
}

// ListAgentMCPToolsHandler 代理 Agent MCP 的只读工具目录：登录即可浏览，不需要凭证，
// 也绝不转发工具调用。失败时给稳定错误码，前端提供重试且不影响接入配置区。
func ListAgentMCPToolsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireAuthenticatedUser(w, r) {
			return
		}
		if svcCtx.AgentMCPCatalog == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable,
				"AGENT_MCP_CATALOG_UNAVAILABLE", "mcp tool catalog is not available")
			return
		}
		tools, err := svcCtx.AgentMCPCatalog.Load(r.Context())
		if err != nil {
			if errors.Is(err, agentmcpcatalog.ErrCatalogUnavailable) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable,
					"AGENT_MCP_CATALOG_UNAVAILABLE", "mcp tool catalog is not available")
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.AgentMCPToolCatalogResponse{
			Total: len(tools),
			Tools: tools,
		})
	}
}

func requireAuthenticatedUser(w http.ResponseWriter, r *http.Request) bool {
	userID, err := logic.GetUserIDFromCtx(r.Context())
	if err != nil || strings.TrimSpace(userID) == "" {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
		return false
	}
	return true
}
