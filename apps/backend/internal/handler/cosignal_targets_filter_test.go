package handler

import (
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"strings"
	"testing"
)

func TestCosignalCandidatesOnlyOwnWorkflowTasks(t *testing.T) {
	raw, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var rows []researchTargetRow
	query := researchTargetCandidates(db, "current-user").Find(&rows)
	sql := query.Statement.SQL.String()
	for _, required := range []string{"w.assignee_user_id=", "w.deleted_at IS NULL", "w.workflow_publication_id IS NOT NULL", "LEFT JOIN workflow_execution_instances", "LEFT JOIN workflow_execution_steps"} {
		if !strings.Contains(sql, required) {
			t.Errorf("candidate query missing %q: %s", required, sql)
		}
	}
	if len(query.Statement.Vars) != 1 || query.Statement.Vars[0] != "current-user" {
		t.Fatalf("owner filter must use authenticated user: %v", query.Statement.Vars)
	}
}
