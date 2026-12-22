package logic

import (
	"context"
	"os"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestActivityBugAbeeInboxAssigneesPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect to integration database")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	// Connection-local temporary tables only; never read or write business tables.
	for _, statement := range []string{
		`SET LOCAL search_path TO pg_temp`,
		`CREATE TEMP TABLE bugs (id uuid PRIMARY KEY, assignee_user_id text, created_by text, watchers jsonb, space_id uuid, project_id uuid, requirement_id uuid, deleted_at timestamptz) ON COMMIT DROP`,
		`CREATE TEMP TABLE work_items (id uuid PRIMARY KEY, assignee_user_id text, status text, deleted_at timestamptz) ON COMMIT DROP`,
		`CREATE TEMP TABLE bug_work_items (bug_id uuid, work_item_id uuid) ON COMMIT DROP`,
		`CREATE TEMP TABLE projects (id uuid PRIMARY KEY, space_id uuid, deleted_at timestamptz) ON COMMIT DROP`,
		`CREATE TEMP TABLE requirements (id uuid PRIMARY KEY, project_id uuid, deleted_at timestamptz) ON COMMIT DROP`,
		`INSERT INTO bugs VALUES ('10000000-0000-4000-8000-000000000001','stale-primary','creator','["watcher"]','20000000-0000-4000-8000-000000000001',NULL,NULL,NULL)`,
		`INSERT INTO work_items VALUES
		 ('30000000-0000-4000-8000-000000000001','handler-a','pending',NULL),
		 ('30000000-0000-4000-8000-000000000002','handler-b','completed',NULL),
		 ('30000000-0000-4000-8000-000000000003','handler-b','pending',NULL),
		 ('30000000-0000-4000-8000-000000000004','removed-handler','pending',NOW()),
		 ('30000000-0000-4000-8000-000000000005',NULL,'pending',NULL)`,
		`INSERT INTO bug_work_items SELECT '10000000-0000-4000-8000-000000000001'::uuid,id FROM work_items`,
	} {
		if err := tx.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := &svc.ServiceContext{DefaultDB: tx}
	l := NewActivityLogic(context.Background(), service)
	assertIDs := func(user string, visible bool) {
		t.Helper()
		ids, err := l.workbenchInboxAssignedBugIDs(user)
		if err != nil {
			t.Fatal(err)
		}
		if visible && !reflect.DeepEqual(ids, []string{"10000000-0000-4000-8000-000000000001"}) || !visible && len(ids) != 0 {
			t.Fatalf("user=%s ids=%v visible=%v", user, ids, visible)
		}
	}
	for _, user := range []string{"handler-a", "handler-b"} {
		assertIDs(user, true) // Multiple assignments must not duplicate the Bug.
	}
	for _, user := range []string{"creator", "watcher", "stale-primary", "removed-handler", "unrelated", ""} {
		assertIDs(user, false)
	}
	if err := tx.Exec(`UPDATE work_items SET assignee_user_id='handler-c' WHERE assignee_user_id='handler-b'`).Error; err != nil {
		t.Fatal(err)
	}
	assertIDs("handler-b", false)
	assertIDs("handler-c", true)
	service.Config.Workbench = config.WorkbenchConf{ExcludedSpaceIDs: []string{"20000000-0000-4000-8000-000000000001"}}
	assertIDs("handler-a", false)
	service.Config.Workbench = config.WorkbenchConf{}
	if err := tx.Exec(`UPDATE bugs SET deleted_at=NOW()`).Error; err != nil {
		t.Fatal(err)
	}
	assertIDs("handler-a", false)
}
