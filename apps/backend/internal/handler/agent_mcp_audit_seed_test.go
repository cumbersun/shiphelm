package handler

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestAgentMCPAuditSeedCoversReadinessExpectations(t *testing.T) {
	seed, err := os.ReadFile(filepath.Join("..", "..", "sql", "seeds", "configure_agent_mcp_permissions_and_audit.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range agentMCPAuditExpectations {
		pattern := `\('` + expected.Method + `'\s*,\s*'` + regexp.QuoteMeta(expected.Path) + `'\s*,\s*true\s*,\s*'[^']+'\s*,\s*'` + expected.Key + `'`
		if !regexp.MustCompile(pattern).Match(seed) {
			t.Errorf("seed missing readiness audit %s %s %s", expected.Key, expected.Method, expected.Path)
		}
	}
}
