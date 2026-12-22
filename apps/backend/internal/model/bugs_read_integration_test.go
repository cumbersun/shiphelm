//go:build integration

package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestBugReadPostgresStablePagesAndScopedTotals(t *testing.T) {
	dsn := os.Getenv("REQ8592_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("REQ8592_TEST_POSTGRES_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	schema := "req8592_bugs_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec(`CREATE SCHEMA "` + schema + `"`)
	defer func() { _, _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`) }()
	exec(`SET search_path TO "` + schema + `"`)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Table(schema + ".bugs").AutoMigrate(&Bugs{}); err != nil {
		t.Fatal(err)
	}
	exec(`ALTER TABLE bugs ALTER COLUMN watchers TYPE jsonb USING watchers::jsonb`)
	exec(`CREATE TABLE bug_work_items(bug_id text,work_item_id text)`)
	exec(`CREATE TABLE work_items(id text,assignee_user_id text,deleted_at timestamptz)`)
	now := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 126; i++ {
		row := Bugs{Id: fmt.Sprintf("11111111-1111-4111-8111-%012d", i), BugNo: fmt.Sprintf("BUG-%d", i), Title: "cross scope", Status: "new", Severity: "major", CreatedAt: now, UpdatedAt: now, PrimaryBusinessId: "other", ProjectId: sql.NullString{String: "project-other", Valid: true}}
		if i > 100 {
			row.Status = "closed"
		}
		if i == 126 {
			row.DeletedAt = sql.NullTime{Time: now, Valid: true}
		}
		if i == 1 {
			row.CreatedBy = sql.NullString{String: "recipient", Valid: true}
		}
		if err := gdb.Table(schema + ".bugs").Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	m := NewBugsModel(sqlx.NewSqlConnFromDB(db)).(*customBugsModel)
	m.table = `"` + schema + `"."bugs"`
	ctx := ctxkey.WithAgentBugReadAll(context.Background())
	filter := BugsFilter{StableOrder: true, ProjectId: "project-other", Keyword: "cross"}
	first, total, err := m.FindList(ctx, filter, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	second, total2, err := m.FindList(ctx, filter, 50, 50)
	if err != nil {
		t.Fatal(err)
	}
	if total != 125 || total2 != 125 || len(first) != 50 || len(second) != 50 || first[0].BugNo != "BUG-125" || second[0].BugNo != "BUG-75" {
		t.Fatalf("unstable/unbounded pages: %d %d %d %d", total, total2, len(first), len(second))
	}
	grouped, err := m.CountGrouped(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	var count, open int64
	for _, row := range grouped {
		count += row.Count
		if row.Status != "closed" {
			open += row.Count
		}
	}
	if count != 125 || open != 100 {
		t.Fatalf("incorrect totals: %d %d", count, open)
	}
	ordinary := BugsFilter{StableOrder: true, BusinessIDs: []string{}, CurrentUserID: "recipient"}
	own, ownTotal, err := m.FindList(context.Background(), ordinary, 0, 50)
	if err != nil || ownTotal != 1 || len(own) != 1 || own[0].BugNo != "BUG-1" {
		t.Fatalf("ordinary scope widened: %d %v", ownTotal, err)
	}
}
