package logic

import (
	"context"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Temporary tables shadow real tables on this transaction's connection; no persistent writes.
func TestAgentProjectLevelPostgres(t *testing.T) {
	dsn := os.Getenv("ABEE_PROJECT_LEVEL_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TEMP TABLE spaces (id TEXT, name TEXT, deleted_at TIMESTAMPTZ) ON COMMIT DROP`,
		`CREATE TEMP TABLE business (id TEXT, name TEXT, deleted_at TIMESTAMPTZ) ON COMMIT DROP`,
		`CREATE TEMP TABLE projects (id TEXT, project_key TEXT, project_code TEXT, name TEXT, status TEXT, priority TEXT, project_type TEXT, project_level TEXT, space_id TEXT, business_id TEXT, lead_business_id TEXT, owner_user_id TEXT, planned_delivery_date TIMESTAMPTZ, updated_at TIMESTAMPTZ, deleted_at TIMESTAMPTZ) ON COMMIT DROP`,
		`INSERT INTO projects (id, project_key, name, status, priority, project_type, project_level, updated_at) VALUES ('s', 'S', 'S project', 'DOING', 'P3', 'business', 'S', now()), ('a', 'A', 'A project', 'DOING', 'P0', 'business', 'A', now()), ('legacy', 'L', 'Legacy project', 'DOING', 'P1', 'business', NULL, now())`,
	}
	for _, statement := range statements {
		if err := tx.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: tx})
	for _, tc := range []struct {
		levels []string
		count  int
	}{
		{[]string{"S"}, 1}, {[]string{"S", "A"}, 2}, {nil, 3},
	} {
		result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{ProjectLevels: tc.levels})
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != tc.count {
			t.Fatalf("levels=%v result=%+v", tc.levels, result)
		}
		for _, item := range result.Projects {
			if item.ID == "s" && item.ProjectLevel != "S" {
				t.Fatalf("level projection=%+v", item)
			}
			if item.ID == "legacy" && item.ProjectLevel != "" {
				t.Fatalf("NULL level must not become priority: %+v", item)
			}
		}
	}
	if _, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{ProjectLevels: []string{"P0"}}); err == nil {
		t.Fatal("invalid level accepted")
	}
}
