package repo

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestAbeeTodoQueryInventoryPrunesUnrelatedGroupsBeforeMemberReads(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	app := "query-inventory-" + uuid.NewString()
	ctx := context.Background()
	now := time.Now().UTC()
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id IN (?,?)", app, app+"-other")
		db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id IN (?,?)", app, app+"-other")
		db.Exec("DELETE FROM lark_abee_group_memberships WHERE app_id=?", app)
		db.Exec("DELETE FROM lark_abee_group_membership_refreshes WHERE app_id=?", app)
	})
	chats := []string{"oc_mine", "oc_reassigned", "oc_empty", "oc_other_actor", "oc_old_generation", "oc_other_env", "oc_other_app"}
	for i := 0; i < 70; i++ {
		chats = append(chats, fmt.Sprintf("oc_unrelated_%d", i))
	}
	membership := NewAbeeGroupMembershipRepository(db)
	if _, err := membership.ApplyCompleteSnapshot(ctx, "test", app, chats, now); err != nil {
		t.Fatal(err)
	}
	store := NewAbeeTodoRepository(db)
	for _, r := range []struct {
		chat, actor, env, app string
		gen                   int
		remote                bool
	}{
		{"oc_mine", "ou_me", "test", app, 1, false}, {"oc_reassigned", "ou_other", "test", app, 1, true},
		{"oc_other_actor", "ou_other", "test", app, 1, false}, {"oc_old_generation", "ou_me", "test", app, 2, false},
		{"oc_other_env", "ou_me", "prod", app, 1, false}, {"oc_other_app", "ou_me", "test", app + "-other", 1, false},
	} {
		item := AbeeTodoItem{Environment: r.env, AppID: r.app, ChatID: r.chat, SourceMessageID: "om_" + uuid.NewString(), SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: r.gen, RunKind: "daily", Summary: "核对验收", AssigneeOpenID: r.actor, DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Hour)}
		if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
			t.Fatalf("seed %v", err)
		}
		if r.remote {
			if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid=? WHERE app_id=? AND chat_id=?", uuid.NewString(), app, r.chat).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	rows, fresh, err := store.QueryChatCandidates(ctx, "test", app, now, 2*time.Minute, 2, "", "ou_me")
	if err != nil || !fresh || len(rows) != 2 || rows[0].ChatID != "oc_mine" || rows[1].ChatID != "oc_reassigned" {
		t.Fatalf("relevant scope %+v fresh=%v err=%v", rows, fresh, err)
	}
	rows, fresh, err = store.QueryChatCandidates(ctx, "test", app, now, 2*time.Minute, 2, "oc_empty", "ou_me")
	if err != nil || !fresh || len(rows) != 1 || rows[0].ChatID != "oc_empty" {
		t.Fatalf("empty current group lost authentication %+v %v", rows, err)
	}
	if _, _, err = store.QueryChatCandidates(ctx, "test", app, now, 2*time.Minute, 1, "", "ou_me"); err == nil {
		t.Fatal("relevant group budget silently truncated")
	}
	if _, fresh, err = store.QueryChatCandidates(ctx, "test", app, now.Add(3*time.Minute), 2*time.Minute, 2, "", "ou_me"); err != nil || fresh {
		t.Fatal("stale membership accepted", err)
	}
	if _, err := membership.ApplyCompleteSnapshot(ctx, "test", app, []string{"oc_empty"}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	rows, fresh, err = store.QueryChatCandidates(ctx, "test", app, now.Add(time.Second), 2*time.Minute, 2, "", "ou_me")
	if err != nil || !fresh || len(rows) != 0 {
		t.Fatalf("left groups remained candidates %+v %v", rows, err)
	}
}
