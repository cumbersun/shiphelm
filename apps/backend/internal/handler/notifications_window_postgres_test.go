package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestNotificationLegacyWindowPostgres(t *testing.T) {
	dsn := os.Getenv("NOTIFICATIONS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	tx := db.Begin()
	defer tx.Rollback()
	schema := "notification_window_" + uuid.NewString()[:8]
	for _, q := range []string{"CREATE SCHEMA " + schema, "SET LOCAL search_path TO " + schema,
		`CREATE TABLE requirement_comments(id uuid PRIMARY KEY, parent_id uuid, entity_id uuid, entity_type text, created_by uuid, content text, created_at timestamptz, deleted_at timestamptz, mentioned_user_ids uuid[])`,
		`CREATE TABLE users(id uuid PRIMARY KEY, username text,avatar_url text DEFAULT '')`,
		`CREATE TABLE workbench_message_reads(comment_id uuid,user_id uuid)`} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	user, root, reply, obj := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ctx := notifications.WithWindow(context.Background())
	start := notifications.WindowStart(ctx)
	if err := tx.Exec(`INSERT INTO users(id,username) VALUES (?, 'sender')`, user).Error; err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		id     string
		parent any
		at     time.Time
		body   string
	}{{root, nil, start.Add(-time.Millisecond), "expired-key"}, {reply, root, start, "recent-key"}} {
		if err := tx.Exec(`INSERT INTO requirement_comments(id,parent_id,entity_id,entity_type,created_by,content,created_at,mentioned_user_ids) VALUES (?,?,?,'requirement',?,?,?,ARRAY[?::uuid])`, r.id, r.parent, obj, user, r.body, r.at, user).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Exec(`INSERT INTO workbench_message_reads VALUES (?,?)`, reply, user).Error; err != nil {
		t.Fatal(err)
	}
	s := &svc.ServiceContext{DefaultDB: tx}
	for _, summary := range []bool{false, true} {
		rows, err := notificationLegacyRowsForTargets(ctx, s, user, "expired-key", summary, nil)
		if err != nil || len(rows) != 1 || rows[0].ID != reply || rows[0].RootID != root || !rows[0].Read || rows[0].Matches {
			t.Fatalf("expired body/read/window mismatch: %+v %v", rows, err)
		}
	}
	rows, err := notificationLegacyRowsForTargets(ctx, s, user, "recent-key", false, []notifications.Group{{Category: "collaboration", ObjectType: "requirement", ObjectID: obj, RootID: root, Legacy: true}})
	if err != nil || len(rows) != 1 || !rows[0].Matches {
		t.Fatal(rows, err)
	}
}
