package model

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
)

func TestAgentMCPPermissionSeedCoversEveryRuntimeRoute(t *testing.T) {
	seedPath := filepath.Join("..", "..", "sql", "seeds", "configure_agent_mcp_permissions_and_audit.sql")
	seedBytes, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	seed := string(seedBytes)
	for _, mapping := range agentmcp.RoutePermissionMappings() {
		pattern := "'" + regexp.QuoteMeta(mapping.AgentKey) + `'\s*,\s*'[^']*'\s*,\s*'` + regexp.QuoteMeta(mapping.Path) + `'\s*,\s*'` + mapping.Method + "'"
		if !regexp.MustCompile(pattern).MatchString(seed) {
			t.Errorf("permission seed is missing runtime route %s %s %s", mapping.AgentKey, mapping.Method, mapping.Path)
		}
	}
}
