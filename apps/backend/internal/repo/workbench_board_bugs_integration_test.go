package repo

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestWorkbenchBugWatcherVisibilityIntegration(t *testing.T) {
	dsn := os.Getenv("WORKBENCH_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKBENCH_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	schema := `
CREATE TEMP TABLE bugs (id text, title text, bug_no text, status text, severity text, bug_type text, client_type text, discovery_method text, discovery_phase text, primary_business_id text, assignee_user_id text, created_by text, watchers jsonb, requirement_id text, project_id text, space_id text, created_at timestamptz, updated_at timestamptz, closed_at timestamptz, deleted_at timestamptz);
CREATE TEMP TABLE users (id text, username text, avatar_url text);
CREATE TEMP TABLE requirements (id text, title text, requirement_no text, summary text, project_id text, deleted_at timestamptz);
CREATE TEMP TABLE projects (id text, space_id text, deleted_at timestamptz);
CREATE TEMP TABLE bug_work_items (bug_id text, work_item_id text);
CREATE TEMP TABLE work_items (id text, assignee_user_id text, deleted_at timestamptz);
INSERT INTO bugs (id, status, watchers, assignee_user_id, created_by, space_id, deleted_at, closed_at) VALUES
('watch-only', 'handling', '["u"]', 'other', 'other', 'visible', NULL, NULL),
('multi-role', 'new', '["u", "other"]', 'u', 'u', 'visible', NULL, NULL),
('unrelated', 'new', '["other"]', 'other', 'other', 'visible', NULL, NULL),
('null-watchers', 'new', NULL, 'other', 'other', 'visible', NULL, NULL),
('deleted', 'new', '["u"]', NULL, NULL, 'visible', now(), NULL),
('hidden', 'new', '["u"]', NULL, NULL, 'hidden-space', NULL, NULL),
('closed-old', 'closed', '["u"]', NULL, NULL, 'visible', NULL, '2026-09-01Z'),
('closed-recent', 'closed', '["u"]', NULL, NULL, 'visible', NULL, '2026-10-07Z');`
	if err := tx.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	r := &workbenchBoardRepository{db: tx, excludedSpaceIDs: []string{"hidden-space"}}
	rows, err := r.FindBoardBugs(context.Background(), " u ", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if want := []string{"closed-recent", "multi-role", "watch-only"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("got %v, want %v", ids, want)
	}
	if err := tx.Exec(`UPDATE bugs SET watchers = '[]' WHERE id = 'watch-only'`).Error; err != nil {
		t.Fatal(err)
	}
	rows, err = r.FindBoardBugs(context.Background(), "u", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == "watch-only" {
			t.Fatal("removed watcher still sees Bug")
		}
	}
}
