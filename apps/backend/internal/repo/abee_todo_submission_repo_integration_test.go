package repo

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeTodoReviewedSubmissionPostgresAtomicReplayAndEditFence(t *testing.T) {
	for _, shared := range []bool{false, true} {
		name := "single"
		if shared {
			name = "shared"
		}
		t.Run(name, func(t *testing.T) { testReviewedSubmissionOwners(t, shared) })
	}
}
func testReviewedSubmissionOwners(t *testing.T, shared bool) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"add_lark_abee_group_todo_runs.sql", "add_lark_abee_group_todos.sql", "add_lark_abee_group_todo_owners.sql", "add_lark_abee_group_todo_due_at.sql", "add_lark_abee_group_todo_object_reference.sql"} {
		body, err := os.ReadFile("../../sql/migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(body)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	app := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		for _, table := range []string{"lark_abee_group_todos", "lark_abee_group_todo_sources", "lark_abee_group_todo_runs"} {
			if err := db.Exec("DELETE FROM "+table+" WHERE environment = 'test' AND app_id = ?", app).Error; err != nil {
				t.Error(err)
			}
		}
	})
	now := time.Date(2026, 10, 20, 5, 0, 0, 0, time.UTC)
	run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 2,
		RunKind: "debug", DebugRunID: "smoke", WindowStart: now.Add(-time.Hour), WindowEnd: now,
		EvidenceDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	runs := NewAbeeTodoRunRepository(db)
	runID, err := runs.Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	digest := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	store := NewAbeeTodoRepository(db)
	base := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_group", SourceMessageID: "om_one",
		SourceVersion: "v1", MembershipGeneration: 2, RunKind: "debug", DebugRunID: "smoke",
		Summary: "核对接口", Description: "源消息证据", AssigneeOpenID: "ou_owner", DueDate: "2026-10-21",
		RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
	if shared {
		base.AssigneeOpenIDs = AbeeTodoOwners{"ou_owner", "ou_second"}
	}
	deadline := time.Date(2026, 10, 21, 4, 0, 0, 0, time.UTC)
	base.DueAt = &deadline
	base.ObjectType, base.ObjectID, base.ObjectReference = "requirement", "406a5cfb-aef8-4c4a-9dcb-2aa8a894a1ce", "REQ-3981"
	base.ObjectVerifiedAt = &now
	submission := []AbeeTodoSubmission{{CandidateHandle: "c1", Item: base}}
	if _, err := runs.RecordReview(ctx, runID, "test", app, run.EvidenceDigest, digest, "ready"); err == nil {
		t.Fatal("ready review was recorded separately from its items")
	}
	if _, err := store.SubmitReviewedRun(ctx, runID, "test", app, "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", digest, submission); err == nil {
		t.Fatal("different evidence was submitted under this run receipt")
	}
	state, err := runs.LoadReviewState(ctx, runID, "test", app, run.EvidenceDigest)
	if err != nil || state.Disposition != "" {
		t.Fatalf("failed preflight left a review: state=%+v err=%v", state, err)
	}
	first, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, submission)
	if err != nil || len(first) != 1 || first[0].ID == "" || first[0].RunID != runID || first[0].CreateToken == "" || first[0].ObjectID != base.ObjectID {
		t.Fatalf("first submit=%+v err=%v", first, err)
	}
	if !SameAbeeTodoOwners(first[0], base) {
		t.Fatal("submitted owners lost")
	}
	if shared {
		changedOwners := append([]AbeeTodoSubmission(nil), submission...)
		changedOwners[0].Item.AssigneeOpenIDs = AbeeTodoOwners{"ou_owner", "ou_third"}
		if _, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, changedOwners); !errors.Is(err, ErrAbeeTodoSourceReconciliation) {
			t.Fatalf("owner mutation accepted: %v", err)
		}
	}
	state, err = runs.LoadReviewState(ctx, runID, "test", app, run.EvidenceDigest)
	if err != nil || state.Disposition != "ready" || state.SubmittedAt == nil || !state.ReviewedAt.Equal(base.RecognizedAt) {
		t.Fatalf("items committed without matching ready receipt: state=%+v err=%v", state, err)
	}
	replay, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, submission)
	if err != nil || len(replay) != 1 || replay[0].ID != first[0].ID || replay[0].RunID != runID || replay[0].CreateToken != first[0].CreateToken {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	clockChanged := append([]AbeeTodoSubmission(nil), submission...)
	later := deadline.Add(time.Hour)
	clockChanged[0].Item.DueAt = &later
	if _, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, clockChanged); !errors.Is(err, ErrAbeeTodoSourceReconciliation) {
		t.Fatalf("changed clock silently replaced frozen deadline: %v", err)
	}
	var wait sync.WaitGroup
	results := make(chan []AbeeTodoItem, 2)
	replayErrors := make(chan error, 2)
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			items, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, submission)
			results <- items
			replayErrors <- err
		}()
	}
	wait.Wait()
	for range 2 {
		if err := <-replayErrors; err != nil {
			t.Fatal("concurrent replay:", err)
		}
		if items := <-results; len(items) != 1 || items[0].ID != first[0].ID {
			t.Fatalf("concurrent replay changed identity: %+v", items)
		}
	}
	changed := base
	changed.SourceVersion = "v2"
	changed.Summary = "修改后的接口"
	newRun := run
	newRun.EvidenceDigest = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	newID, err := runs.Freeze(ctx, newRun)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SubmitReviewedRun(ctx, newID, "test", app, newRun.EvidenceDigest, digest, []AbeeTodoSubmission{{CandidateHandle: "c1", Item: changed}}); !errors.Is(err, ErrAbeeTodoSourceReconciliation) {
		t.Fatalf("edited source was not fenced: %v", err)
	}
	state, err = runs.LoadReviewState(ctx, newID, "test", app, newRun.EvidenceDigest)
	if err != nil || state.Disposition != "" || state.SubmittedAt != nil {
		t.Fatalf("reconciliation failure left a ready receipt: state=%+v err=%v", state, err)
	}
	second := base
	second.SourceMessageID = "om_two"
	second.Summary = "检查回归"
	bad := base
	bad.SourceMessageID = "om_three"
	bad.Summary = "其他事项"
	bad.ChatID = "oc_other"
	if _, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, []AbeeTodoSubmission{
		{CandidateHandle: "c2", Item: second}, {CandidateHandle: "c3", Item: bad},
	}); err == nil {
		t.Fatal("cross-chat batch was accepted")
	}
	var count int64
	if err := db.Raw(`SELECT count(*) FROM lark_abee_group_todos WHERE environment = 'test' AND app_id = ?`, app).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("partial batch committed: count=%d err=%v", count, err)
	}
	if _, err := store.CancelSource(ctx, "test", app, "oc_group", "om_two"); err != nil {
		t.Fatal(err)
	}
	before := base
	before.SourceMessageID = "om_before"
	before.Summary = "先写入但应回滚"
	if _, err := store.SubmitReviewedRun(ctx, newID, "test", app, newRun.EvidenceDigest, digest, []AbeeTodoSubmission{
		{CandidateHandle: "c4", Item: before}, {CandidateHandle: "c2", Item: second},
	}); err == nil {
		t.Fatal("partial batch with recalled source was accepted")
	}
	state, err = runs.LoadReviewState(ctx, newID, "test", app, newRun.EvidenceDigest)
	if err != nil || state.Disposition != "" || state.SubmittedAt != nil {
		t.Fatalf("partial batch left a ready receipt: state=%+v err=%v", state, err)
	}
	if err := db.Raw(`SELECT count(*) FROM lark_abee_group_todos WHERE environment = 'test' AND app_id = ?`, app).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("partial batch survived rollback: count=%d err=%v", count, err)
	}
	if _, err := store.SubmitReviewedRun(ctx, runID, "test", app, run.EvidenceDigest, digest, []AbeeTodoSubmission{{CandidateHandle: "c2", Item: second}}); err == nil {
		t.Fatal("recalled source was submitted")
	}
}
