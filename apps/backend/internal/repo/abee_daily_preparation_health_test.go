package repo

import (
	"context"
	"testing"
	"time"
)

func TestDailyPreparationDeadlineReportsMissingAndNotReadyWithoutWrites(t *testing.T) {
	db, delivery, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	if err := db.Exec(`UPDATE lark_chat_bindings SET created_at='2026-10-19T00:00:00+08:00'`).Error; err != nil {
		t.Fatal(err)
	}
	deadline := j.WindowEnd.Add(8*time.Hour + 15*time.Minute)
	reader := NewAbeeDailyPreparationHealthRepository(db, j.Environment, j.AppID, j.ChatID, 0)
	check := func(code string) {
		t.Helper()
		rows, err := reader.AutoFailures(ctx, j.WindowStart, j.WindowEnd, deadline)
		if err != nil || len(rows) != 1 || rows[0].Code != code || rows[0].ChatID != j.ChatID {
			t.Fatalf("readiness=%+v err=%v", rows, err)
		}
	}
	check("DAILY_DRAFT_NOT_READY")
	var before string
	db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&before)
	if before != "CLAIMED" {
		t.Fatal("readiness observer changed job")
	}
	if err := delivery.StageDraft(ctx, j, draft, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET draft_ready_at=? WHERE id=?::uuid`, deadline.Add(-time.Minute), j.ID).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := reader.AutoFailures(ctx, j.WindowStart, j.WindowEnd, deadline)
	if err != nil || len(rows) != 0 {
		t.Fatal("ready draft falsely reported failed", err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET draft_ready_at=? WHERE id=?::uuid`, deadline.Add(time.Second), j.ID).Error; err != nil {
		t.Fatal(err)
	}
	check("DAILY_DRAFT_LATE")
	if err := db.Exec(`DELETE FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	check("DAILY_JOB_MISSING")
	candidate := AbeeDailyChatCandidate{ChatID: j.ChatID, Scope: "unbound", Generation: 3, JoinedAt: j.WindowStart.Add(-time.Hour)}
	rows, err = reader.OrdinaryFailures(ctx, candidate, j.WindowStart, j.WindowEnd, deadline)
	if err != nil || len(rows) != 1 || rows[0].Code != "DAILY_JOB_MISSING" {
		t.Fatal("ordinary missing-job boundary", err)
	}
	if _, err := reader.OrdinaryFailures(ctx, AbeeDailyChatCandidate{ChatID: "oc_other", Scope: "unbound", Generation: 3, JoinedAt: candidate.JoinedAt}, j.WindowStart, j.WindowEnd, deadline); err == nil {
		t.Fatal("ordinary health escaped approved group")
	}
	var n int64
	db.Table("lark_abee_daily_summary_jobs").Count(&n)
	if n != 0 {
		t.Fatal("deadline check retroactively enqueued a missed job")
	}
	other := NewAbeeDailyPreparationHealthRepository(db, j.Environment, j.AppID, "oc_unapproved", 0)
	rows, err = other.AutoFailures(ctx, j.WindowStart, j.WindowEnd, deadline)
	if err != nil || len(rows) != 0 {
		t.Fatal("health observation escaped pinned chat", err)
	}
}
