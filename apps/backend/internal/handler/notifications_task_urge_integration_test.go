package handler

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// An isolated transaction/schema verifies the real PostgreSQL query, not a
// mocked SQL string. No production records or notification delivery are used.
func TestTaskUrgePostgresSourceContract(t *testing.T) {
	dsn := os.Getenv("NOTIFICATIONS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	f := newNotificationTargetFixture(t, 1)
	pg, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := pg.DB()
	defer raw.Close()
	tx := pg.Begin()
	defer tx.Rollback()
	schema := "notification_urge_" + uuid.NewString()[:8]
	for _, statement := range []string{
		`CREATE SCHEMA ` + schema, `SET LOCAL search_path TO ` + schema,
		`CREATE TABLE users(id uuid PRIMARY KEY,username text,avatar_url text)`,
		`CREATE TABLE projects(id uuid PRIMARY KEY,name text,space_id uuid)`,
		`CREATE TABLE requirements(id uuid PRIMARY KEY,requirement_no text,title text,project_id uuid,deleted_at timestamptz)`,
		`CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,node_code text)`,
		`CREATE TABLE work_items(id uuid PRIMARY KEY,title text,work_item_no text,status text,requirement_node_id uuid,deleted_at timestamptz)`,
		`CREATE TABLE task_urges(id uuid PRIMARY KEY,work_item_id uuid,requirement_id uuid,operator_user_id uuid,recipient_user_id uuid,created_at timestamptz,read_at timestamptz)`,
		`CREATE INDEX task_urges_recipient_created_at_idx ON task_urges(recipient_user_id,created_at DESC)`,
	} {
		if err := tx.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.s.DefaultDB = tx
	user, other, req, task, node, project, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	f.rows.rows[req] = &model.Requirements{Id: req, BusinessId: sql.NullString{String: "biz", Valid: true}}
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users VALUES (?, '产品同学', '')`, []any{other}},
		{`INSERT INTO projects VALUES (?, '项目', ?)`, []any{project, space}},
		{`INSERT INTO requirements VALUES (?, 'REQ-1', '需求', ?, NULL)`, []any{req, project}},
		{`INSERT INTO requirement_nodes VALUES (?, 'development')`, []any{node}},
		{`INSERT INTO work_items VALUES (?, '开发任务', 'WI-1', 'completed', ?, NULL)`, []any{task, node}},
	} {
		if err := tx.Exec(statement.sql, statement.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		id, recipient, at := uuid.NewString(), user, time.Now().UTC()
		var read any
		if i == 0 {
			id = fixtureUrgeID
			read = at
		}
		if i == 2 {
			recipient = other
		}
		if i == 3 {
			at = at.Add(-8 * 24 * time.Hour)
		}
		if err := tx.Exec(`INSERT INTO task_urges VALUES (?,?,?,?,?,?,?)`, id, task, req, other, recipient, at, read).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
	// Normalize scope exactly as the HTTP layer does.
	ctx = workbenchRequestContext(httptest.NewRequest("GET", "/api/notifications", nil).WithContext(ctx), user)
	rows, err := notificationTaskUrges(ctx, f.s, user, nil)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%v error=%v", rows, err)
	}
	compact, err := notificationTaskUrgeCandidates(ctx, f.s, user, nil, true)
	if err != nil || len(compact) != len(rows) {
		t.Fatalf("compact rows=%v error=%v", compact, err)
	}
	byID := map[string]notifications.Group{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, row := range compact {
		full := byID[row.ID]
		if row.Kind != full.Kind || row.RequirementID != full.RequirementID || row.Version != full.Version || row.LegacyRead != full.LegacyRead {
			t.Fatalf("compact row has different unread inputs: %v vs %v", row, full)
		}
	}
	rows, err = notificationTaskUrges(ctx, f.s, user, []notifications.Target{{ID: taskUrgeNotificationPrefix + fixtureUrgeID}})
	if err != nil || len(rows) != 1 || !rows[0].LegacyRead || !rows[0].TaskCompleted || rows[0].ProjectName != "项目" || rows[0].NodeCode != "development" {
		t.Fatalf("rows=%v error=%v", rows, err)
	}
	rows, err = notificationTaskUrges(ctx, f.s, other, []notifications.Target{{ID: taskUrgeNotificationPrefix + fixtureUrgeID}})
	if err != nil || len(rows) != 0 {
		t.Fatal("other recipient gained access", rows, err)
	}
	if err := tx.Exec(`UPDATE work_items SET deleted_at=NOW() WHERE id=?`, task).Error; err != nil {
		t.Fatal(err)
	}
	rows, err = notificationTaskUrges(ctx, f.s, user, nil)
	if err != nil || len(rows) != 0 {
		t.Fatal("deleted task visible", rows, err)
	}
}
