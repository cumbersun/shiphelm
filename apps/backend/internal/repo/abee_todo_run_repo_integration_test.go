package repo

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeTodoRunRepositoryPostgresReplayAndReviewFence(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_runs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal("apply TODO run migration:", err)
	}
	ctx := context.Background()
	app := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM lark_abee_group_todo_runs WHERE environment = 'test' AND app_id = ?`, app).Error; err != nil {
			t.Error(err)
		}
	})
	store := NewAbeeTodoRunRepository(db)
	start := time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)
	run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1,
		RunKind: "debug", DebugRunID: "req6493-smoke", WindowStart: start, WindowEnd: start.Add(10 * time.Minute),
		EvidenceDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	var wait sync.WaitGroup
	ids := make(chan string, 2)
	errs := make(chan error, 2)
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			id, err := store.Freeze(ctx, run)
			ids <- id
			errs <- err
		}()
	}
	wait.Wait()
	first := <-ids
	second := <-ids
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if first == "" || first != second {
		t.Fatalf("concurrent replay made multiple runs: %q %q", first, second)
	}
	loaded, err := store.Load(ctx, first, "test", app)
	if err != nil || loaded.ID != first || loaded.ChatID != run.ChatID ||
		loaded.EvidenceDigest != run.EvidenceDigest || !loaded.WindowStart.Equal(start) {
		t.Fatalf("frozen run load=%+v err=%v", loaded, err)
	}
	if _, err := store.Load(ctx, first, "test", "other-app"); err == nil {
		t.Fatal("cross-app run load was accepted")
	}
	conflict := run
	conflict.EvidenceDigest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if id, err := store.Freeze(ctx, conflict); err != nil || id == "" || id == first {
		t.Fatalf("changed evidence did not make a new revision: id=%q err=%v", id, err)
	}
	conflict = run
	conflict.ContractDigest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if id, err := store.Freeze(ctx, conflict); err != nil || id == "" || id == first {
		t.Fatalf("changed expert contract did not make a new revision: id=%q err=%v", id, err)
	}
	reviewDigest := "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	if _, err := store.RecordReview(ctx, first, "test", app, run.EvidenceDigest, reviewDigest, "ready"); err == nil {
		t.Fatal("ready review was recorded without items")
	}
	var firstReviewedAt time.Time
	for range 2 {
		reviewedAt, err := store.RecordReview(ctx, first, "test", app, run.EvidenceDigest, reviewDigest, "no_todo")
		if err != nil {
			t.Fatalf("exact review replay rejected: %v", err)
		}
		if reviewedAt.IsZero() || (!firstReviewedAt.IsZero() && !reviewedAt.Equal(firstReviewedAt)) {
			t.Fatalf("review timestamp changed on replay: first=%s replay=%s", firstReviewedAt, reviewedAt)
		}
		firstReviewedAt = reviewedAt
	}
	loaded, err = store.Load(ctx, first, "test", app)
	if err != nil || loaded.ReviewDisposition != "no_todo" ||
		!loaded.ReviewedAt.Equal(firstReviewedAt) || loaded.SubmittedAt != nil {
		t.Fatalf("reviewed run load=%+v err=%v", loaded, err)
	}
	if _, err := store.RecordReview(ctx, first, "test", app, run.EvidenceDigest,
		"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "no_todo"); err == nil {
		t.Fatal("changed model result overwrote first review")
	}
	if _, err := store.RecordReview(ctx, first, "test", app, run.EvidenceDigest, reviewDigest, "deferred"); err == nil {
		t.Fatal("changed disposition overwrote first review")
	}
	if _, err := store.RecordReview(ctx, first, "test", "other-app", run.EvidenceDigest, reviewDigest, "no_todo"); err == nil {
		t.Fatal("cross-app review was accepted")
	}
	otherGeneration := run
	otherGeneration.MembershipGeneration = 2
	if id, err := store.Freeze(ctx, otherGeneration); err != nil || id == first {
		t.Fatalf("rejoined group reused prior generation: id=%q err=%v", id, err)
	}
}
