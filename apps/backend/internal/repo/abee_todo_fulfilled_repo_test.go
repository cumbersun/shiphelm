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
	"sync"
	"testing"
	"time"
)

func TestAbeeTodoFulfilledPostgres(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := "fulfilled-" + uuid.NewString()
	store := NewAbeeTodoRepository(db)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM lark_abee_group_todo_completion_intents WHERE todo_id IN (SELECT id FROM lark_abee_group_todos WHERE app_id=?)`, app)
		db.Exec(`DELETE FROM lark_abee_group_todo_done_evidence WHERE todo_id IN (SELECT id FROM lark_abee_group_todos WHERE app_id=?)`, app)
		db.Exec(`DELETE FROM lark_abee_group_todos WHERE app_id=?`, app)
		db.Exec(`DELETE FROM lark_abee_group_todo_sources WHERE app_id=?`, app)
		db.Exec(`DELETE FROM lark_abee_message_reaction_sources WHERE app_id=?`, app)
	})
	seed := func(message string) AbeeTodoDoneProof {
		t.Helper()
		now := time.Now().UTC()
		item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_fixture", SourceMessageID: message, SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "isolated", Summary: "fixture", AssigneeOpenID: "ou_b", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Hour)}
		if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
			t.Fatalf("enqueue: %v %v", ok, err)
		}
		if err := db.Raw(`SELECT *,to_char(due_date,'YYYY-MM-DD') AS due_date FROM lark_abee_group_todos WHERE app_id=? AND source_message_id=?`, app, message).Scan(&item).Error; err != nil {
			t.Fatal(err)
		}
		reaction := larkopenapi.MessageReaction{ReactionID: "r1", ActionTime: "1792581403413"}
		reaction.Operator.OperatorID = "ou_b"
		reaction.Operator.OperatorType = "user"
		reaction.ReactionType.EmojiType = "DONE"
		snapshot, _ := json.Marshal([]larkopenapi.MessageReaction{reaction})
		if err := db.Exec(`INSERT INTO lark_abee_message_reaction_sources(environment,app_id,chat_id,message_id,generation,applied_generation,snapshot,snapshot_version,checked_at) VALUES ('test',?,'oc_fixture',?,1,1,?::jsonb,?,now())`, app, message, string(snapshot), strings.Repeat("a", 64)).Error; err != nil {
			t.Fatal(err)
		}
		return AbeeTodoDoneProof{Item: item, Reaction: reaction, ReactionGeneration: 1, SnapshotVersion: strings.Repeat("a", 64), VerifiedAt: now}
	}
	t.Run("durable-remote-intent", func(t *testing.T) {
		p := seed("om_remote_intent")
		p.Item.Status = "CREATED"
		p.Item.TaskGUID = "fixture-guid"
		p.Item.SourceURL = "https://example.test/source"
		if err := db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid=?,source_url=? WHERE id=?::uuid`, p.Item.TaskGUID, p.Item.SourceURL, p.Item.ID).Error; err != nil {
			t.Fatal(err)
		}
		action := time.UnixMilli(1792581403413)
		start := AbeeTodoCompletionStart{TaskUpdatedAt: action.Add(-time.Second), ActivationAt: action.Add(-time.Hour), AttemptAt: time.Now().UTC().Truncate(time.Millisecond)}
		id, ok, err := store.BeginDoneCompletion(ctx, p, start)
		if err != nil || !ok || id == "" {
			t.Fatalf("begin %v %v", ok, err)
		}
		scope := AbeeTodoDoneScope{Environment: "test", AppID: app, ChatIDs: []string{"oc_fixture"}, DebugRunID: "isolated"}
		sources, scanErr := store.ListDoneSources(ctx, scope, "", "", 4)
		if scanErr != nil || len(sources) != 0 {
			t.Fatal("in-flight Done must use reconciliation rather than the new-declaration budget", sources, scanErr)
		}
		siblings, scanErr := store.ListDoneSourceItems(ctx, scope, "oc_fixture", p.Item.SourceMessageID)
		if scanErr != nil || len(siblings) != 1 || siblings[0].ID != p.Item.ID || siblings[0].DueDate != p.Item.DueDate {
			t.Fatal("complete sibling scan", scanErr)
		}
		if err := db.Exec(`UPDATE lark_abee_group_todo_completion_intents SET attempted_at=now()-interval '2 minutes' WHERE id=?::uuid`, id).Error; err != nil {
			t.Fatal(err)
		}
		reconcile, scanErr := store.ListDoneReconciliation(ctx, scope, "", 4)
		if scanErr != nil || len(reconcile) != 1 || reconcile[0].IntentID != id || reconcile[0].ID != p.Item.ID || reconcile[0].TaskGUID != p.Item.TaskGUID {
			t.Fatal("scoped intent scan", reconcile, scanErr)
		}
		wrongScope := scope
		wrongScope.DebugRunID = "other"
		hidden, scanErr := store.ListDoneReconciliation(ctx, wrongScope, "", 4)
		if scanErr != nil || len(hidden) != 0 {
			t.Fatal("debug intent leaked", scanErr)
		}
		if _, ok, err := store.BeginDoneCompletion(ctx, p, start); err != nil || ok {
			t.Fatalf("duplicate begin %v %v", ok, err)
		}
		if ok, err := store.FinishDoneCompletion(ctx, id, p.Item, "UNKNOWN", nil); err != nil || !ok {
			t.Fatalf("unknown %v %v", ok, err)
		}
		saved, _, err := store.Load(ctx, p.Item.ID, "test", app)
		if err != nil || saved.Status != "CREATED" || saved.CompletedAt != nil {
			t.Fatal("unknown became complete", err)
		}
		if _, ok, err := store.BeginDoneCompletion(ctx, p, start); err != nil || ok {
			t.Fatalf("unknown retried %v %v", ok, err)
		}
		completed := time.Now().UTC().Truncate(time.Millisecond)
		if ok, err := store.FinishDoneCompletion(ctx, id, p.Item, "VERIFIED", &completed); err != nil || !ok {
			t.Fatalf("read-only reconciliation %v %v", ok, err)
		}
		saved, _, err = store.Load(ctx, p.Item.ID, "test", app)
		if err != nil || saved.Status != "COMPLETED" || saved.CompletedAt == nil || !saved.CompletedAt.Equal(completed) {
			t.Fatal("verified fact not persisted", err)
		}
	})

	t.Run("expired-local-fulfillment", func(t *testing.T) {
		p := seed("om_expired")
		p.NotAfter = time.Now().Add(-time.Second)
		if ok, err := store.FulfillBeforeCreate(ctx, p); err != nil || ok {
			t.Fatal("expired proof applied", ok, err)
		}
	})
	t.Run("remote-cancellation-wins", func(t *testing.T) {
		p := seed("om_cancel_remote")
		p.Item.Status = "CREATED"
		p.Item.TaskGUID = "cancel-guid"
		p.Item.SourceURL = "https://example.test/source"
		if err := db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid=?,source_url=? WHERE id=?::uuid`, p.Item.TaskGUID, p.Item.SourceURL, p.Item.ID).Error; err != nil {
			t.Fatal(err)
		}
		action := time.UnixMilli(1792581403413)
		start := AbeeTodoCompletionStart{TaskUpdatedAt: action.Add(-time.Second), ActivationAt: action.Add(-time.Hour), AttemptAt: time.Now().UTC()}
		id, ok, err := store.BeginDoneCompletion(ctx, p, start)
		if err != nil || !ok {
			t.Fatal("begin", err)
		}
		if _, err := store.CancelSource(ctx, "test", app, "oc_fixture", p.Item.SourceMessageID); err != nil {
			t.Fatal(err)
		}
		at := time.Now().UTC()
		if ok, err := store.FinishDoneCompletion(ctx, id, p.Item, "VERIFIED", &at); err != nil || !ok {
			t.Fatal("receipt", err)
		}
		saved, _, err := store.Load(ctx, p.Item.ID, "test", app)
		if err != nil || saved.Status != "CANCEL_PENDING" || saved.CompletedAt != nil {
			t.Fatal("completion overwrote cancellation", err)
		}
	})

	t.Run("intent-invalidated-before-dispatch", func(t *testing.T) {
		p := seed("om_invalidated_remote")
		p.Item.Status = "CREATED"
		p.Item.TaskGUID = "invalidated-guid"
		p.Item.SourceURL = "https://example.test/source"
		if err := db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid=?,source_url=? WHERE id=?::uuid`, p.Item.TaskGUID, p.Item.SourceURL, p.Item.ID).Error; err != nil {
			t.Fatal(err)
		}
		action := time.UnixMilli(1792581403413)
		start := AbeeTodoCompletionStart{TaskUpdatedAt: action.Add(-time.Second), ActivationAt: action.Add(-time.Hour), AttemptAt: time.Now().UTC()}
		id, ok, err := store.BeginDoneCompletion(ctx, p, start)
		if err != nil || !ok {
			t.Fatal(err)
		}
		if ok, err := store.FinishDoneCompletion(ctx, id, p.Item, "INVALIDATED", nil); err != nil || !ok {
			t.Fatal("invalidate", err)
		}
		if _, ok, err := store.BeginDoneCompletion(ctx, p, start); err != nil || ok {
			t.Fatal("invalidated declaration replayed", err)
		}
	})

	t.Run("concurrent-consumers", func(t *testing.T) {
		p := seed("om_concurrent")
		var wg sync.WaitGroup
		results := make(chan bool, 2)
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); ok, err := store.FulfillBeforeCreate(ctx, p); results <- ok; errs <- err }()
		}
		wg.Wait()
		close(results)
		close(errs)
		count := 0
		for ok := range results {
			if ok {
				count++
			}
		}
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if count != 1 {
			t.Fatalf("applied %d times", count)
		}
	})
	t.Run("prechecking-fence", func(t *testing.T) {
		p := seed("om_prechecking")
		if err := db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',revision=revision+1,locked_until=now()+interval '1 minute' WHERE id=?::uuid`, p.Item.ID).Error; err != nil {
			t.Fatal(err)
		}
		p.Item.Status = "PRECHECKING"
		p.Item.Revision++
		if ok, err := store.FulfillBeforeCreate(ctx, p); err != nil || !ok {
			t.Fatalf("precheck fulfillment: %v %v", ok, err)
		}
		if _, ok, err := store.PromotePrecheckedClaim(ctx, p.Item, 60, "https://example.test/source"); err != nil || ok {
			t.Fatal("late creation was not fenced", err)
		}
	})

	p := seed("om_success")
	if ok, err := store.FulfillBeforeCreate(ctx, p); err != nil || !ok {
		t.Fatalf("fulfill: %v %v", ok, err)
	}
	saved, found, err := store.Load(ctx, p.Item.ID, "test", app)
	if err != nil || !found || saved.Status != "FULFILLED" || saved.FulfilledAt == nil || saved.CompletedAt != nil || saved.TaskGUID != "" {
		t.Fatalf("wrong fulfillment: %+v %v", saved, err)
	}
	if ok, err := store.FulfillBeforeCreate(ctx, p); err != nil || ok {
		t.Fatalf("duplicate: %v %v", ok, err)
	}
	if _, err := store.CancelSource(ctx, "test", app, "oc_fixture", "om_success"); err != nil {
		t.Fatal(err)
	}
	saved, _, err = store.Load(ctx, p.Item.ID, "test", app)
	if err != nil || saved.Status != "CANCELLED" || saved.FulfilledAt == nil || saved.CompletedAt != nil {
		t.Fatal("recall must preserve local evidence without completion", err)
	}
	for _, scenario := range []string{"removed", "recalled", "revision", "creating", "ambiguous"} {
		t.Run(scenario, func(t *testing.T) {
			p := seed("om_" + scenario)
			switch scenario {
			case "removed":
				db.Exec(`UPDATE lark_abee_message_reaction_sources SET generation=2 WHERE app_id=? AND message_id=?`, app, p.Item.SourceMessageID)
			case "recalled":
				if _, err := store.CancelSource(ctx, "test", app, "oc_fixture", p.Item.SourceMessageID); err != nil {
					t.Fatal(err)
				}
			case "revision":
				db.Exec(`UPDATE lark_abee_group_todos SET revision=revision+1 WHERE id=?::uuid`, p.Item.ID)
			case "creating":
				db.Exec(`UPDATE lark_abee_group_todos SET status='CREATING',locked_until=now()+interval '1 minute' WHERE id=?::uuid`, p.Item.ID)
			case "ambiguous":
				other := p.Item
				other.SourceItemKey = "two"
				if ok, err := store.Enqueue(ctx, other); err != nil || !ok {
					t.Fatal("sibling", err)
				}
			}
			if ok, err := store.FulfillBeforeCreate(ctx, p); err != nil || ok {
				t.Fatalf("unsafe fulfillment: %v %v", ok, err)
			}
		})
	}
}
