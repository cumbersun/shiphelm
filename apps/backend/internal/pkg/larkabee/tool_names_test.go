package larkabee

import "testing"

func TestCanonicalCodriveMCPToolName(t *testing.T) {
	for _, name := range []string{"mcp__codriver_agent_mcp__codrive_abee_todos", "mcp_codrive_abee_todos", "codrive.abee.todos"} {
		if got := CanonicalCodriveMCPToolName(name); got != "mcp_codrive_abee_todos" {
			t.Errorf("%s became %s", name, got)
		}
	}
	for _, name := range []string{"ask_user_input", "mcp__other__codrive_abee_todos", "codrive.abee.todos/forged"} {
		if got := CanonicalCodriveMCPToolName(name); got != name {
			t.Errorf("unrelated name changed: %s", name)
		}
	}
}
