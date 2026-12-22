package repo

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
)

func TestAbeeReactionReceiptDurabilityAndGenerationFence(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	b, err := os.ReadFile("../../sql/migrations/add_lark_abee_message_reactions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	store := NewAbeeReactionRepository(db, "test", "app", []string{"oc_allowed"})
	e := AbeeReactionReceipt{EventID: "evt1", ChatID: "oc_allowed", MessageID: "om_source", OperatorID: "ou_B", OperatorType: "user", EmojiType: "OK", ActionTime: time.Now().UTC()}
	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			if _, err := store.Observe(context.Background(), e); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	claims, err := store.Claim(context.Background(), 4, 60)
	if err != nil || len(claims) != 1 || claims[0].Generation != 1 {
		t.Fatalf("duplicate event dirtied source twice: %+v %v", claims, err)
	}
	first := claims[0]
	e.EventID = "evt2"
	e.Removed = true
	if ok, err := store.Observe(context.Background(), e); err != nil || !ok {
		t.Fatalf("remove receipt: %v %v", ok, err)
	}
	if ok, err := store.Complete(context.Background(), first, []byte(`[]`)); err != nil || ok {
		t.Fatalf("stale reconciliation committed: %v %v", ok, err)
	}
	claims, err = store.Claim(context.Background(), 4, 60)
	if err != nil || len(claims) != 1 || claims[0].Generation != 2 {
		t.Fatalf("new generation lost: %+v %v", claims, err)
	}
	current := claims[0]
	if ok, err := store.Complete(context.Background(), first, []byte(`[]`)); err != nil || ok {
		t.Fatalf("old lease stole newer claim: %v %v", ok, err)
	}
	if ok, err := store.Complete(context.Background(), current, []byte(`[]`)); err != nil || !ok {
		t.Fatalf("current read did not commit: %v %v", ok, err)
	}
	if claims, err := store.Claim(context.Background(), 4, 60); err != nil || len(claims) != 0 {
		t.Fatalf("completed snapshot requeued: %+v %v", claims, err)
	}
	e.EventID = "evt3"
	e.ChatID = "oc_other"
	if _, err := store.Observe(context.Background(), e); err == nil {
		t.Fatal("unpinned group persisted")
	}
	var n int64
	db.Table("lark_abee_message_reaction_events").Count(&n)
	if n != 2 {
		t.Fatalf("wrong receipt count %d", n)
	}
	e.ChatID = "oc_allowed"
	e.EventID = "evt_pending"
	if _, err := store.Observe(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	other := NewAbeeReactionRepository(db, "test", "another-app", []string{"oc_allowed"})
	if claims, err := other.Claim(context.Background(), 4, 60); err != nil || len(claims) != 0 {
		t.Fatalf("cross-app claim %+v %v", claims, err)
	}
}

func TestAbeeReactionReceiptRollbackLeaseRecoveryAndInvalidSnapshot(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	b, err := os.ReadFile("../../sql/migrations/add_lark_abee_message_reactions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	// Reapplying this additive migration must preserve existing data.
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	store := NewAbeeReactionRepository(db, "test", "app", []string{"oc_allowed"})
	e := AbeeReactionReceipt{EventID: "evt", ChatID: "oc_allowed", MessageID: "om_source", OperatorID: "ou_B", OperatorType: "user", EmojiType: "OK", ActionTime: time.Now().UTC()}
	db.Exec(`ALTER TABLE lark_abee_message_reaction_sources ADD CONSTRAINT fixture_reject CHECK(message_id<>'om_source')`)
	if ok, err := store.Observe(context.Background(), e); err == nil || ok {
		t.Fatalf("queue failure not atomic: %v %v", ok, err)
	}
	var n int64
	db.Table("lark_abee_message_reaction_events").Count(&n)
	if n != 0 {
		t.Fatal("receipt committed without queue")
	}
	db.Exec(`ALTER TABLE lark_abee_message_reaction_sources DROP CONSTRAINT fixture_reject`)
	if _, err := store.Observe(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	conflict := e
	conflict.OperatorID = "ou_C"
	if _, err := store.Observe(context.Background(), conflict); err == nil {
		t.Fatal("event identity reused for different actor")
	}
	first, err := store.Claim(context.Background(), 1, 30)
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim: %+v %v", first, err)
	}
	if _, err := store.Complete(context.Background(), first[0], []byte(`null`)); err == nil {
		t.Fatal("missing read accepted as empty set")
	}
	if _, err := store.Complete(context.Background(), first[0], []byte(`[{"reaction_id":"r1"}]`)); err == nil {
		t.Fatal("incomplete actor/time evidence accepted as authoritative reaction set")
	}
	db.Exec(`UPDATE lark_abee_message_reaction_sources SET locked_until=now()-interval '1 second'`)
	second, err := store.Claim(context.Background(), 1, 30)
	if err != nil || len(second) != 1 || second[0].LeaseID == first[0].LeaseID {
		t.Fatalf("crashed claim not recoverable: %+v %v", second, err)
	}
	if ok, err := store.Complete(context.Background(), first[0], []byte(`[]`)); err != nil || ok {
		t.Fatalf("old lease completed after takeover: %v %v", ok, err)
	}
	if ok, err := store.Retry(context.Background(), second[0], time.Second, "REACTION_READ_FAILED"); err != nil || !ok {
		t.Fatalf("retry: %v %v", ok, err)
	}
	var state struct {
		AppliedGeneration int64
		CheckedAt         *time.Time
		LastErrorCode     string
	}
	db.Table("lark_abee_message_reaction_sources").Take(&state)
	if state.AppliedGeneration != 0 || state.CheckedAt != nil || state.LastErrorCode != "REACTION_READ_FAILED" {
		t.Fatalf("failed read became an authoritative empty set: %+v", state)
	}
}
