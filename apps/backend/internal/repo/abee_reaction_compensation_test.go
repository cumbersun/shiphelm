package repo

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestAbeeReactionTodoCompensationIsScopedAndRotatesWithoutNotifications(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, name := range []string{"add_lark_abee_group_todos.sql", "add_lark_abee_group_todo_owners.sql", "add_lark_abee_message_reactions.sql"} {
		b, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Exec(string(b)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	membership := NewAbeeGroupMembershipRepository(db)
	if _, err := membership.ApplyCompleteSnapshot(ctx, "test", "app", []string{"oc_allowed", "oc_other"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		msg, chat  string
		generation int
		recalled   bool
	}{{"om_old_pending", "oc_allowed", 1, false}, {"om_second", "oc_allowed", 1, false}, {"om_wrong_generation", "oc_allowed", 2, false}, {"om_recalled", "oc_allowed", 1, true}, {"om_other_group", "oc_other", 1, false}} {
		if err := db.Exec(`INSERT INTO lark_abee_group_todo_sources(environment,app_id,chat_id,source_message_id,recalled_at,created_at)VALUES('test','app',?,?,CASE WHEN ? THEN now() ELSE NULL END,now()-interval '90 days')`, x.chat, x.msg, x.recalled).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO lark_abee_group_todos(environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,summary,assignee_open_id,due_date,recognized_at,create_after)VALUES('test','app',?,?,'one','v1',?,'test','ou_owner',current_date,now()-interval '90 days',now()+interval '1 hour')`, x.chat, x.msg, x.generation).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := NewAbeeReactionRepository(db, "test", "app", []string{"oc_allowed"})
	if n, err := s.ScheduleTodoRefreshes(ctx, time.Minute, 2*time.Minute, 7, 1); err != nil || n != 1 {
		t.Fatalf("seed: %d %v", n, err)
	}
	claims, err := s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %#v %v", claims, err)
	}
	first := claims[0]
	if first.MessageID != "om_old_pending" {
		t.Fatalf("old unfinished source silently expired: %#v", first)
	}
	if n, err := s.ScheduleTodoRefreshes(ctx, time.Minute, 2*time.Minute, 7, 2); err != nil || n != 1 {
		t.Fatalf("dirty source reseeded or blocked fair progress: %d %v", n, err)
	}
	if ok, err := s.Complete(ctx, first, []byte(`[]`)); err != nil || !ok {
		t.Fatalf("poll invalidated in-flight generation: %v %v", ok, err)
	}
	claims, err = s.Claim(ctx, 2, 60)
	if err != nil || len(claims) != 1 || claims[0].MessageID != "om_second" {
		t.Fatalf("scope leaked: %#v %v", claims, err)
	}
	if ok, err := s.Complete(ctx, claims[0], []byte(`[]`)); err != nil || !ok {
		t.Fatal(err)
	}
	if n, err := s.ScheduleTodoRefreshes(ctx, time.Minute, 2*time.Minute, 7, 2); err != nil || n != 0 {
		t.Fatalf("fresh set polled again: %d %v", n, err)
	}
	if err := db.Exec(`UPDATE lark_abee_message_reaction_sources SET checked_at=now()-interval '2 minutes' WHERE message_id=?`, first.MessageID).Error; err != nil {
		t.Fatal(err)
	}
	if n, err := s.ScheduleTodoRefreshes(ctx, time.Minute, 2*time.Minute, 7, 2); err != nil || n != 1 {
		t.Fatalf("missing notification not compensated: %d %v", n, err)
	}
	claims, err = s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 {
		t.Fatal(err)
	}
	if ok, err := s.CompleteRecalled(ctx, claims[0]); err != nil || !ok {
		t.Fatalf("known recalled source: %v %v", ok, err)
	}
	if n, err := s.ScheduleTodoRefreshes(ctx, time.Minute, 2*time.Minute, 7, 2); err != nil || n != 0 {
		t.Fatalf("terminal recall immediately polled again: %d %v", n, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_membership_refreshes SET refreshed_at=now()-interval '1 hour'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`DELETE FROM lark_abee_message_reaction_sources`).Error; err != nil {
		t.Fatal(err)
	}
	if n, err := s.ScheduleTodoRefreshes(ctx, time.Minute, 2*time.Minute, 7, 2); err != nil || n != 0 {
		t.Fatalf("stale membership allowed polling: %d %v", n, err)
	}
}
