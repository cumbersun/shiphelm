package review

import (
	"context"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// All fixtures are transaction-local temporary tables; no application data is changed.
func TestAutoPassMatchesCurrentCompletionIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_REVIEW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE requirements(id uuid,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,node_code text,completed_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,status text,work_item_type text,completed_at timestamptz,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE audit_logs(action_type text,context jsonb,created_at timestamptz) ON COMMIT DROP;`)
	id := "11111111-1111-4111-8111-111111111111"
	old := time.Date(2026, 9, 15, 1, 0, 0, 123456000, time.UTC)
	current := old.Add(time.Hour)
	exec("INSERT INTO requirements VALUES(?,'ACTIVE',NULL)", id)
	exec("INSERT INTO requirement_nodes VALUES(?,'start',?,NULL)", id, old)
	exec(`INSERT INTO work_items VALUES(?,?,?,'completed','review',?,'{"review":{"reviewType":"REQUIREMENT_INFO_REVIEW"}}',NULL)`, id, id, id, old)
	exec(`INSERT INTO audit_logs VALUES('REQUIREMENT_INFO_REVIEW_AUTO_PASSED',jsonb_build_object('workItemId',?::text,'completionVersion',?::text),?)`, id, old.Format(time.RFC3339Nano), old)
	service := NewService(tx, nil, nil, time.Minute)
	check := func(t *testing.T, want bool) {
		t.Helper()
		item, err := service.loadWorkItem(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if item.AutoPassed != want {
			t.Fatalf("autoPassed=%v, want %v (status=%s)", item.AutoPassed, want, item.Status)
		}
	}
	t.Run("current automatic pass", func(t *testing.T) { check(t, true) })
	exec("UPDATE work_items SET status='in_progress',completed_at=NULL")
	exec("UPDATE requirement_nodes SET completed_at=?", current)
	t.Run("rollback then enabled review", func(t *testing.T) { check(t, false) })
	exec("UPDATE work_items SET status='completed',completed_at=?", current.Add(time.Minute))
	t.Run("new manual confirmation does not reuse old audit", func(t *testing.T) { check(t, false) })
	exec("UPDATE work_items SET completed_at=?", current)
	t.Run("same completion time alone cannot reuse old audit", func(t *testing.T) { check(t, false) })
	exec(`INSERT INTO audit_logs VALUES('REQUIREMENT_INFO_REVIEW_AUTO_PASSED',jsonb_build_object('workItemId',?::text,'completionVersion',?::text),?)`, id, current.Format(time.RFC3339Nano), current)
	t.Run("later automatic pass remains supported", func(t *testing.T) { check(t, true) })
}
