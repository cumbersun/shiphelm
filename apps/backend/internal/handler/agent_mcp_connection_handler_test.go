package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/agentmcpcatalog"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
)

func authenticatedRequest(method, path string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	return req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
}

func TestAgentMCPConnectionReturnsConfiguredEndpoints(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		AgentMCP: config.AgentMCPConf{PublicBaseURL: "http://gate-codriver-pre.fulltrust.link/"},
	}}
	rec := httptest.NewRecorder()
	GetAgentMCPConnectionHandler(svcCtx).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/agent/mcp-connection"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"endpoint":"http://gate-codriver-pre.fulltrust.link/agent-mcp/external/mcp"`,
		`"cursor_endpoint":"http://gate-codriver-pre.fulltrust.link/agent-mcp/external/cursor/mcp"`,
		`"server_name":"codrive"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
}

func TestAgentMCPConnectionWithoutConfigFailsClosed(t *testing.T) {
	rec := httptest.NewRecorder()
	GetAgentMCPConnectionHandler(&svc.ServiceContext{}).
		ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/agent/mcp-connection"))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeErrorCode(t, rec.Body.String()); code != "MCP_ENDPOINT_NOT_CONFIGURED" {
		t.Fatalf("code=%s", code)
	}
	// 未配置时不能把内部地址或堆栈甩给前端。
	if strings.Contains(rec.Body.String(), "fulltrust.link") || strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("must not leak internal addresses: %s", rec.Body.String())
	}
}

func TestAgentMCPToolsReturnsCatalog(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tools":[{"name":"codrive.user.me","title":"用户 · 读取当前用户","description":"读取当前用户","kind":"read","requires_confirmation":false,"input_schema":{"type":"object","properties":{}}}]}`))
	}))
	defer upstream.Close()

	svcCtx := &svc.ServiceContext{AgentMCPCatalog: agentmcpcatalog.New(upstream.URL)}
	rec := httptest.NewRecorder()
	ListAgentMCPToolsHandler(svcCtx).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/agent/mcp-tools"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"total":1`) || !strings.Contains(rec.Body.String(), `codrive.user.me`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestAgentMCPToolsReportsUnavailableUpstream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer upstream.Close()

	rec := httptest.NewRecorder()
	ListAgentMCPToolsHandler(&svc.ServiceContext{AgentMCPCatalog: agentmcpcatalog.New(upstream.URL)}).
		ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/agent/mcp-tools"))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeErrorCode(t, rec.Body.String()); code != "AGENT_MCP_CATALOG_UNAVAILABLE" {
		t.Fatalf("code=%s body=%s", code, rec.Body.String())
	}
}

func TestAgentMCPToolsWithoutClientIsUnavailable(t *testing.T) {
	rec := httptest.NewRecorder()
	ListAgentMCPToolsHandler(&svc.ServiceContext{}).
		ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/agent/mcp-tools"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAgentMCPEndpointsRequireAuthentication(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"connection": GetAgentMCPConnectionHandler(&svc.ServiceContext{Config: config.Config{AgentMCP: config.AgentMCPConf{PublicBaseURL: "http://x"}}}),
		"tools":      ListAgentMCPToolsHandler(&svc.ServiceContext{}),
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/agent/mcp-tools", nil))
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAgentMCPStatisticsServiceRoute(t *testing.T) {
	outer := rest.MustNewServer(rest.RestConf{})
	defer outer.Stop()
	sc := &svc.ServiceContext{Config: config.Config{AgentMCP: config.AgentMCPConf{ServiceToken: "unit"}}, ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}}
	RegisterOuterRoutes(outer, sc)
	const path = "/api/agent/mcp-statistics"
	route := findRoute(outer.Routes(), http.MethodPost, path)
	if route == nil {
		t.Fatal("missing statistics service route")
	}
	for _, tc := range []struct {
		token  string
		status int
	}{{"", 401}, {"invalid", 401}, {"unit", 400}} {
		// A malformed batch reaches the ingest validator only after channel authentication.
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("invalid"))
		req.Header.Set("X-MCP-Service-Token", tc.token)
		rec := httptest.NewRecorder()
		route.Handler(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("unexpected response: %d", rec.Code)
		}
	}
}
