package repo

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSharedTodoPostgresPersistenceQueryAndFullDone(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	app := "shared-" + uuid.NewString()
	store := NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	t.Cleanup(func() {
		db.Exec(`DELETE FROM lark_abee_group_todo_done_evidence WHERE todo_id IN (SELECT id FROM lark_abee_group_todos WHERE app_id=?)`, app)
		for _, table := range []string{"lark_abee_group_todos", "lark_abee_group_todo_sources", "lark_abee_message_reaction_sources"} {
			db.Exec("DELETE FROM "+table+" WHERE app_id=?", app)
		}
	})
	item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_shared", SourceMessageID: "om_shared", SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "共同核对", AssigneeOpenID: "ou_a", AssigneeOpenIDs: AbeeTodoOwners{"ou_a", "ou_b"}, DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Hour)}
	if ok, e := store.Enqueue(ctx, item); e != nil || !ok {
		t.Fatalf("enqueue %v %v", ok, e)
	}
	if ok, e := store.Enqueue(ctx, item); e != nil || ok {
		t.Fatalf("replay %v %v", ok, e)
	}
	rows, _, _, e := store.ListQueryCandidates(ctx, AbeeTodoQueryFilter{Environment: "test", AppID: app, AssigneeOpenID: "ou_b", Groups: []AbeeDailyChatCandidate{{ChatID: item.ChatID, Generation: 1}}, Cutoff: now, Limit: 10})
	if e != nil || len(rows) != 1 || !SameAbeeTodoOwners(item, rows[0]) {
		t.Fatalf("second owner query rows=%+v err=%v", rows, e)
	}
	item = rows[0]
	loaded, ok, e := store.Load(ctx, item.ID, "test", app)
	if e != nil || !ok || !SameAbeeTodoOwners(loaded, item) {
		t.Fatalf("load %v %v", ok, e)
	}
	a := larkopenapi.MessageReaction{ReactionID: "a", ActionTime: "1792581403413"}
	a.Operator.OperatorID = "ou_a"
	a.Operator.OperatorType = "user"
	a.ReactionType.EmojiType = "DONE"
	b := a
	b.ReactionID = "b"
	b.ActionTime = "1792581403414"
	b.Operator.OperatorID = "ou_b"
	setSnapshot := func(rs []larkopenapi.MessageReaction) {
		raw, _ := json.Marshal(rs)
		if e := db.Exec(`INSERT INTO lark_abee_message_reaction_sources(environment,app_id,chat_id,message_id,generation,applied_generation,snapshot,snapshot_version,checked_at) VALUES ('test',?,?,?,1,1,?::jsonb,?,now()) ON CONFLICT(environment,app_id,chat_id,message_id) DO UPDATE SET snapshot=excluded.snapshot,checked_at=now()`, app, item.ChatID, item.SourceMessageID, string(raw), strings.Repeat("a", 64)).Error; e != nil {
			t.Fatal(e)
		}
	}
	proof := AbeeTodoDoneProof{Item: item, Reaction: b, Reactions: []larkopenapi.MessageReaction{a, b}, ReactionGeneration: 1, SnapshotVersion: strings.Repeat("a", 64), VerifiedAt: now}
	setSnapshot([]larkopenapi.MessageReaction{b})
	if ok, e := store.FulfillBeforeCreate(ctx, proof); e != nil || ok {
		t.Fatalf("partial durable snapshot authorized full Done %v %v", ok, e)
	}
	setSnapshot([]larkopenapi.MessageReaction{a, b})
	proof.Reactions = nil
	if ok, e := store.FulfillBeforeCreate(ctx, proof); e != nil || ok {
		t.Fatalf("missing full proof authorized %v %v", ok, e)
	}
	proof.Reactions = []larkopenapi.MessageReaction{a, b}
	if ok, e := store.FulfillBeforeCreate(ctx, proof); e != nil || !ok {
		t.Fatalf("all owners rejected %v %v", ok, e)
	}
	if ok, e := store.FulfillBeforeCreate(ctx, proof); e != nil || ok {
		t.Fatalf("duplicate completion %v %v", ok, e)
	}
	var count int64
	if err := db.Raw(`SELECT jsonb_array_length(reactions) FROM lark_abee_group_todo_owner_done_evidence WHERE todo_id=?::uuid`, item.ID).Scan(&count).Error; err != nil || count != 2 {
		t.Fatalf("full proof not retained %d %v", count, err)
	}
	loaded, ok, e = store.Load(ctx, item.ID, "test", app)
	if e != nil || !ok || loaded.Status != "FULFILLED" || !SameAbeeTodoOwners(loaded, item) {
		t.Fatalf("final %+v %v", loaded, e)
	}
}
