package svc

import (
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestNewAgentMCPCatalogClientFallsBackToPublicBaseURL(t *testing.T) {
	if client := newAgentMCPCatalogClient(config.Config{
		AgentMCP: config.AgentMCPConf{PublicBaseURL: "https://example.test"},
	}); client == nil {
		t.Fatal("catalog client must fall back to PublicBaseURL when CatalogBaseURL is empty")
	}
	if client := newAgentMCPCatalogClient(config.Config{}); client != nil {
		t.Fatal("without a configured address the client must be nil instead of pointing nowhere")
	}
}

// NewServiceContext 要连库、连 Redis，测试里跑不起来；而 handler 单测都是手工
// 构造 ServiceContext，字段忘了赋值一样能编译、能过测——真实进程里却是
// /api/agent/mcp-tools 永远 503。这条退一步扫源码，把「构造函数确实接上了」钉住。
func TestServiceContextWiresAgentMCPCatalog(t *testing.T) {
	source, err := os.ReadFile("service_context.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "AgentMCPCatalog: newAgentMCPCatalogClient(c)") {
		t.Fatal("NewServiceContext must assign AgentMCPCatalog, otherwise the tool catalog endpoint is always unavailable")
	}
}
