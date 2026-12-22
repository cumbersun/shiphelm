package logic

import (
	"os"
	"strings"
	"testing"
)

func TestAgentSkillDisabledMigrationContract(t *testing.T) {
	canonical, err := os.ReadFile("../../sql/migrations/add_agent_skill_disabled.sql")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := os.ReadFile("../../../../scripts/sql/V033__agent_skill_disabled.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != string(deployment) {
		t.Fatal("deployment migration differs")
	}
	if !strings.Contains(string(canonical), "ADD COLUMN IF NOT EXISTS disabled boolean NOT NULL DEFAULT false") {
		t.Fatal("existing bindings must remain enabled; migration must be idempotent")
	}
}
