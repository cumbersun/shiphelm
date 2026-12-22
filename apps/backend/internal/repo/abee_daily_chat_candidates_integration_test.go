package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeDailyChatCandidatesRequireFreshMembershipAndPreserveScope(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_memberships.sql")
	if err != nil || tx.Exec(string(migration)).Error != nil {
		t.Fatalf("membership migration: %v", err)
	}
	if err := tx.Exec(`CREATE TEMP TABLE lark_chat_bindings (
      chat_id text NOT NULL, object_type text NOT NULL, bind_source text NOT NULL, deleted_at timestamptz
    ) ON COMMIT DROP`).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`INSERT INTO lark_chat_bindings (chat_id, object_type, bind_source, deleted_at)
      VALUES ('oc_auto', 'requirement', 'auto', NULL),
             ('oc_manual', 'requirement', 'manual', NULL),
             ('oc_deleted', 'requirement', 'auto', now())`).Error; err != nil {
		t.Fatal(err)
	}
	store := NewAbeeGroupMembershipRepository(tx)
	ctx := context.Background()
	now := time.Date(2026, 10, 20, 8, 20, 0, 0, time.UTC)
	if _, err := store.ApplyCompleteSnapshot(ctx, "test", "app-dev", []string{"oc_auto", "oc_manual", "oc_deleted", "oc_plain"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApplyCompleteSnapshot(ctx, "test", "other-app", []string{"oc_other"}, now); err != nil {
		t.Fatal(err)
	}
	rows, fresh, err := store.DailyChatCandidates(ctx, "test", "app-dev", now, 5*time.Minute, 10)
	if err != nil || !fresh || len(rows) != 4 {
		t.Fatalf("candidate inventory rows=%+v fresh=%v err=%v", rows, fresh, err)
	}
	// 新入群的证据起点是观察当天（UTC+8）零点。
	dayStart := time.Date(2026, 10, 20, 0, 0, 0, 0, time.FixedZone("UTC+08:00", 8*60*60))
	want := map[string]string{"oc_auto": "auto_requirement", "oc_manual": "other_binding", "oc_deleted": "unbound", "oc_plain": "unbound"}
	for _, row := range rows {
		if row.Scope != want[row.ChatID] || row.Generation != 1 || !row.JoinedAt.Equal(dayStart) {
			t.Fatalf("wrong candidate classification or generation: %+v", row)
		}
		delete(want, row.ChatID)
	}
	if len(want) != 0 {
		t.Fatalf("missing candidates: %v", want)
	}
	if _, fresh, err := store.DailyChatCandidates(ctx, "test", "app-dev", now.Add(6*time.Minute), 5*time.Minute, 10); err != nil || fresh {
		t.Fatalf("stale membership authorized inventory: fresh=%v err=%v", fresh, err)
	}
	if _, _, err := store.DailyChatCandidates(ctx, "test", "app-dev", now, 5*time.Minute, 3); err == nil {
		t.Fatal("candidate budget silently truncated a joined group")
	}
	if _, err := store.ApplyCompleteSnapshot(ctx, "test", "app-dev", []string{"oc_plain"}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApplyCompleteSnapshot(ctx, "test", "app-dev", []string{"oc_auto", "oc_plain"}, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, fresh, err = store.DailyChatCandidates(ctx, "test", "app-dev", now.Add(2*time.Minute), 5*time.Minute, 10)
	if err != nil || !fresh || len(rows) != 2 || rows[0].ChatID != "oc_auto" || rows[0].Generation != 2 ||
		!rows[0].JoinedAt.Equal(now.Add(time.Minute)) { // 同日重进：起点为上次退群时刻
		t.Fatalf("rejoined group reused old generation: rows=%+v fresh=%v err=%v", rows, fresh, err)
	}
}
