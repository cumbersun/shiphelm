package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Run only against a disposable PostgreSQL database.
func TestAbeeGroupMembershipPostgresRefreshAndGeneration(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_memberships.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(sql)).Error; err != nil {
		t.Fatal("apply membership migration:", err)
	}
	ctx := context.Background()
	app := "req6493-" + uuid.NewString()
	otherApp := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM lark_abee_group_memberships WHERE environment = 'test' AND app_id IN (?, ?)`, app, otherApp).Error; err != nil {
			t.Error(err)
		}
		if err := db.Exec(`DELETE FROM lark_abee_group_membership_refreshes WHERE environment = 'test' AND app_id IN (?, ?)`, app, otherApp).Error; err != nil {
			t.Error(err)
		}
	})
	store := NewAbeeGroupMembershipRepository(db)
	base := time.Date(2026, 10, 19, 14, 0, 0, 0, time.UTC)
	before, err := store.Status(ctx, "test", app, "oc_one", base, 5*time.Minute)
	if err != nil || before.State != AbeeGroupUnknown {
		t.Fatalf("missing refresh status=%+v err=%v", before, err)
	}
	for _, tc := range []struct {
		app         string
		ids         []string
		at          time.Time
		wantApplied bool
	}{
		{app, []string{"oc_one", "oc_two"}, base, true},
		{otherApp, []string{"oc_one"}, base, true},
		{app, []string{"oc_one"}, base.Add(time.Minute), true},
		{app, []string{"oc_two"}, base, false}, // old complete refresh cannot resurrect a departed group
	} {
		applied, err := store.ApplyCompleteSnapshot(ctx, "test", tc.app, tc.ids, tc.at)
		if err != nil || applied != tc.wantApplied {
			t.Fatalf("refresh app=%s ids=%v applied=%v err=%v", tc.app, tc.ids, applied, err)
		}
	}
	// 入群当天进群前的消息也要进日报和待办：首次观察到的群，证据起点是观察当天（UTC+8）零点，
	// 而不是轮询看到它的那一刻。
	dayStart := time.Date(2026, 10, 19, 0, 0, 0, 0, time.FixedZone("UTC+08:00", 8*60*60))
	first, err := store.Status(ctx, "test", app, "oc_one", base.Add(time.Minute), 5*time.Minute)
	if err != nil || first.State != AbeeGroupJoined || !first.FirstSeenAt.Equal(dayStart) || !first.JoinedAt.Equal(dayStart) {
		t.Fatalf("first join must start at local day start: status=%+v err=%v", first, err)
	}
	status, err := store.Status(ctx, "test", app, "oc_two", base.Add(time.Minute), 5*time.Minute)
	if err != nil || status.State != AbeeGroupLeft || status.Generation != 1 || status.LastLeftAt.IsZero() {
		t.Fatalf("left status=%+v err=%v", status, err)
	}
	absent, err := store.Status(ctx, "test", app, "oc_never_seen", base.Add(time.Minute), 5*time.Minute)
	if err != nil || absent.State != AbeeGroupLeft || absent.Generation != 0 || !absent.FirstSeenAt.IsZero() {
		t.Fatalf("fresh absent status=%+v err=%v", absent, err)
	}
	other, err := store.Status(ctx, "test", otherApp, "oc_one", base.Add(time.Minute), 5*time.Minute)
	if err != nil || other.State != AbeeGroupJoined {
		t.Fatalf("other app affected: %+v %v", other, err)
	}
	_, err = store.ApplyCompleteSnapshot(ctx, "test", app, []string{"oc_one", "oc_two"}, base.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// 同一天退群又重进：起点取上次退群时刻，不重复处理上一代已覆盖的消息。
	rejoined, err := store.Status(ctx, "test", app, "oc_two", base.Add(2*time.Minute), 5*time.Minute)
	if err != nil || rejoined.State != AbeeGroupJoined || rejoined.Generation != 2 || !rejoined.FirstSeenAt.Equal(dayStart) || !rejoined.JoinedAt.Equal(status.LastLeftAt) {
		t.Fatalf("rejoin status=%+v err=%v", rejoined, err)
	}
	stale, err := store.Status(ctx, "test", app, "oc_two", base.Add(10*time.Minute), 5*time.Minute)
	if err != nil || stale.State != AbeeGroupUnknown {
		t.Fatalf("stale membership treated as joined: %+v %v", stale, err)
	}
	joined, fresh, err := store.JoinedChats(ctx, "test", app, base.Add(2*time.Minute), 5*time.Minute)
	if err != nil || !fresh || len(joined) != 2 || joined[0] != "oc_one" || joined[1] != "oc_two" {
		t.Fatalf("joined chats=%v fresh=%v err=%v", joined, fresh, err)
	}
	joined, fresh, err = store.JoinedChats(ctx, "test", app, base.Add(10*time.Minute), 5*time.Minute)
	if err != nil || fresh || len(joined) != 0 {
		t.Fatalf("stale joined chats=%v fresh=%v err=%v", joined, fresh, err)
	}
	joined, fresh, err = store.JoinedChats(ctx, "test", otherApp, base.Add(time.Minute), 5*time.Minute)
	if err != nil || !fresh || len(joined) != 1 || joined[0] != "oc_one" {
		t.Fatalf("other app joined chats=%v fresh=%v err=%v", joined, fresh, err)
	}
}
