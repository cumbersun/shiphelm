package repo

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestAbeeReactionRecalledSourcePreservesHistoryAndFencesOldReads(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	b, err := os.ReadFile("../../sql/migrations/add_lark_abee_message_reactions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := NewAbeeReactionRepository(db, "test", "app", []string{"oc_allowed"})
	e := AbeeReactionReceipt{EventID: "one", ChatID: "oc_allowed", MessageID: "om_source", OperatorID: "ou_owner", OperatorType: "user", EmojiType: "OK", ActionTime: time.Now().UTC()}
	if _, err := s.Observe(ctx, e); err != nil {
		t.Fatal(err)
	}
	claims, err := s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 {
		t.Fatal(err)
	}
	if ok, err := s.Complete(ctx, claims[0], []byte(`[{"reaction_id":"r1","operator":{"operator_id":"ou_owner","operator_type":"user"},"reaction_type":{"emoji_type":"OK"},"action_time":"1000"}]`)); err != nil || !ok {
		t.Fatal(err)
	}
	var before struct {
		SnapshotVersion string
		CheckedAt       time.Time
	}
	if err := db.Raw(`SELECT snapshot_version,checked_at FROM lark_abee_message_reaction_sources`).Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	e.EventID = "two"
	if _, err := s.Observe(ctx, e); err != nil {
		t.Fatal(err)
	}
	claims, err = s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 {
		t.Fatal(err)
	}
	current := claims[0]
	if ok, err := s.CompleteRecalled(ctx, current); err != nil || !ok {
		t.Fatalf("recall failed: %v %v", ok, err)
	}
	var after struct {
		SnapshotVersion, LastErrorCode string
		CheckedAt                      time.Time
		Generation, AppliedGeneration  int64
	}
	if err := db.Raw(`SELECT snapshot_version,checked_at,last_error_code,generation,applied_generation FROM lark_abee_message_reaction_sources`).Scan(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.SnapshotVersion != before.SnapshotVersion || !after.CheckedAt.Equal(before.CheckedAt) || after.LastErrorCode != "SOURCE_RECALLED" || after.Generation != after.AppliedGeneration {
		t.Fatalf("history lost or recall not terminal: %#v", after)
	}
	if rows, err := s.Claim(ctx, 1, 60); err != nil || len(rows) != 0 {
		t.Fatal("known recall kept retrying")
	}
	e.EventID = "three"
	if _, err := s.Observe(ctx, e); err != nil {
		t.Fatal(err)
	}
	claims, err = s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 {
		t.Fatal(err)
	}
	old := claims[0]
	e.EventID = "four"
	if _, err := s.Observe(ctx, e); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.CompleteRecalled(ctx, old); err != nil || ok {
		t.Fatal("newer notification overwritten by old recall read")
	}
	claims, err = s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 || claims[0].Generation != 4 {
		t.Fatal("new generation not released")
	}
	if ok, err := s.CompleteRecalled(ctx, old); err != nil || ok {
		t.Fatal("old lease invalidated newer one")
	}
}

func TestAbeeReactionExplicitRecallInvalidatesInFlightReadOnce(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	b, err := os.ReadFile("../../sql/migrations/add_lark_abee_message_reactions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := NewAbeeReactionRepository(db, "test", "app", []string{"oc_allowed"})
	if _, err := s.Observe(ctx, AbeeReactionReceipt{EventID: "evt", ChatID: "oc_allowed", MessageID: "om_source", OperatorID: "ou_owner", OperatorType: "user", EmojiType: "OK", ActionTime: time.Now()}); err != nil {
		t.Fatal(err)
	}
	claims, err := s.Claim(ctx, 1, 60)
	if err != nil || len(claims) != 1 {
		t.Fatal(err)
	}
	if ok, err := s.ObserveSourceRecall(ctx, "oc_allowed", "om_source"); err != nil || !ok {
		t.Fatalf("explicit recall: %v %v", ok, err)
	}
	if ok, err := s.ObserveSourceRecall(ctx, "oc_allowed", "om_source"); err != nil || ok {
		t.Fatal("duplicate recall changed generation again")
	}
	if ok, err := s.Complete(ctx, claims[0], []byte(`[]`)); err != nil || ok {
		t.Fatal("in-flight read resurrected recalled source")
	}
	if ok, err := s.ObserveSourceRecall(ctx, "oc_allowed", "om_unknown"); err != nil || ok {
		t.Fatal("recall fabricated reaction evidence for unknown message")
	}
	other := NewAbeeReactionRepository(db, "test", "other-app", []string{"oc_allowed"})
	if ok, err := other.ObserveSourceRecall(ctx, "oc_allowed", "om_source"); err != nil || ok {
		t.Fatal("cross-app invalidation")
	}
	var state struct {
		Generation, AppliedGeneration int64
		LastErrorCode                 string
	}
	if err := db.Raw(`SELECT generation,applied_generation,last_error_code FROM lark_abee_message_reaction_sources`).Scan(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.Generation != 2 || state.AppliedGeneration != 2 || state.LastErrorCode != "SOURCE_RECALLED" {
		t.Fatalf("recall state: %#v", state)
	}
}
