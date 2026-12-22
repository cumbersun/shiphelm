package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoDonePressureSkipsColdSnapshotsAndConsumedDeclarations(t *testing.T) {
	db := tasklistPipelineDB(t)
	for _, file := range []string{"add_lark_abee_message_reactions.sql", "add_lark_abee_group_todo_completion_intents.sql"} {
		b, err := os.ReadFile("../../sql/migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Exec(string(b)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	scope := repo.AbeeTodoDoneScope{Environment: "test", AppID: "done-pressure", ChatIDs: []string{"oc_group"}, DebugRunID: "campaign"}
	seed := func(id, emoji, actor string) repo.AbeeTodoItem {
		i := repo.AbeeTodoItem{Environment: scope.Environment, AppID: scope.AppID, ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: scope.DebugRunID, SourceMessageID: id, SourceItemKey: "one", SourceVersion: "v1", Summary: "独立核对记录", AssigneeOpenID: "ou_owner", DueDate: now.Add(time.Hour).Format(time.DateOnly), RecognizedAt: now.Add(-time.Hour), CreateAfter: now.Add(-time.Minute)}
		if ok, err := store.Enqueue(ctx, i); err != nil || !ok {
			t.Fatal(err)
		}
		var row struct{ ID string }
		db.Raw(`SELECT id FROM lark_abee_group_todos WHERE app_id=? AND source_message_id=?`, scope.AppID, id).Scan(&row)
		i, _, err := store.Load(ctx, row.ID, i.Environment, i.AppID)
		if err != nil {
			t.Fatal(err)
		}
		r := larkopenapi.MessageReaction{ReactionID: "reaction-" + id, ActionTime: fmt.Sprint(now.UnixMilli())}
		r.Operator.OperatorID = actor
		r.Operator.OperatorType = "user"
		r.ReactionType.EmojiType = emoji
		b, _ := json.Marshal([]larkopenapi.MessageReaction{r})
		if err = db.Exec(`INSERT INTO lark_abee_message_reaction_sources(environment,app_id,chat_id,message_id,generation,applied_generation,snapshot,snapshot_version,checked_at) VALUES ('test',?,'oc_group',?,1,1,?::jsonb,?,now())`, scope.AppID, id, string(b), strings.Repeat("a", 64)).Error; err != nil {
			t.Fatal(err)
		}
		return i
	}
	for i := 0; i < 32; i++ {
		emoji := "OK"
		if i%2 == 0 {
			emoji = "Get"
		}
		seed(fmt.Sprintf("om_%02d", i), emoji, "ou_owner")
	}
	seed("om_40_not_owner", "DONE", "ou_other")
	wanted := seed("om_90_real_done", "DONE", "ou_owner")
	check := func(want int) {
		rows, err := store.ListDoneSources(ctx, scope, "", "", 4)
		if err != nil || len(rows) != want || (want == 1 && rows[0].MessageID != wanted.SourceMessageID) {
			t.Fatalf("cold/consumed work occupied fresh Done budget: rows=%+v err=%v", rows, err)
		}
	}
	check(1)
	// An unresolved request belongs to reconciliation, never another PATCH.
	if err := db.Exec(`INSERT INTO lark_abee_group_todo_completion_intents(todo_id,source_version,actor_open_id,reaction_id,action_time_ms,snapshot_version,reaction_generation,task_guid,item_revision,task_updated_at,activation_at,attempted_at,status) VALUES (?::uuid,'v1','ou_owner',?,?,?,1,'original-guid',0,now()-interval '2 minutes',now()-interval '1 hour',now()-interval '2 minutes','UNKNOWN')`, wanted.ID, "reaction-"+wanted.SourceMessageID, now.UnixMilli(), strings.Repeat("a", 64)).Error; err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := db.Exec(`UPDATE lark_abee_group_todo_completion_intents SET status='VERIFIED',remote_completed_at=now(),verified_at=now() WHERE todo_id=?::uuid`, wanted.ID).Error; err != nil {
		t.Fatal(err)
	}
	check(0)
	// A genuinely new declaration remains eligible, with all owner/source/
	// activation gates still enforced by the existing consumer afterwards.
	if err := db.Exec(`UPDATE lark_abee_message_reaction_sources SET snapshot=jsonb_set(snapshot,'{0,reaction_id}','"new-reaction"'::jsonb) WHERE message_id=?`, wanted.SourceMessageID).Error; err != nil {
		t.Fatal(err)
	}
	check(1)
}
