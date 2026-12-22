package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeDailyOrdinaryJobGenerationIsolatedAndFresh(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	for _, path := range []string{"../../sql/migrations/add_lark_abee_daily_summary_jobs.sql", "../../sql/migrations/add_lark_abee_daily_interruption_budget.sql", "../../sql/migrations/add_lark_abee_daily_summary_state_snapshot.sql", "../../sql/migrations/add_lark_abee_group_memberships.sql", "../../sql/migrations/add_lark_abee_daily_ordinary_job_scope.sql"} {
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec(string(migration)).Error; err != nil {
			t.Fatalf("migration %s: %v", path, err)
		}
	}
	ordinaryMigration, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_ordinary_job_scope.sql")
	if err != nil || tx.Exec(string(ordinaryMigration)).Error != nil {
		t.Fatalf("ordinary migration is not idempotent: %v", err)
	}
	if err := tx.Exec(`CREATE TEMP TABLE lark_chat_bindings (chat_id text NOT NULL, object_type text NOT NULL, bind_source text NOT NULL, deleted_at timestamptz) ON COMMIT DROP`).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	day := time.Date(2026, 10, 20, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	if err := tx.Exec(`INSERT INTO lark_abee_daily_summary_jobs
		(environment, app_id, chat_id, local_date, run_kind, window_start, window_end, group_scope, membership_generation, membership_joined_at)
		VALUES ('test', 'abee-dev', 'oc_key', ?::date, 'daily', ?, ?, 'unbound', 1, ?),
		       ('test', 'abee-dev', 'oc_key', ?::date, 'daily', ?, ?, 'unbound', 2, ?)`,
		day.Format("2006-01-02"), day.UTC(), day.AddDate(0, 0, 1).UTC(), day.Add(8*time.Hour).UTC(),
		day.Format("2006-01-02"), day.UTC(), day.AddDate(0, 0, 1).UTC(), day.Add(9*time.Hour).UTC()).Error; err != nil {
		t.Fatalf("same-day join generations still collide: %v", err)
	}
	joined := day.Add(8 * time.Hour)
	firstSchedule := day.AddDate(0, 0, 1).Add(6 * time.Hour)
	members := NewAbeeGroupMembershipRepository(tx)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain"}, joined); err != nil {
		t.Fatal(err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain"}, firstSchedule); err != nil {
		t.Fatal(err)
	}
	jobs := &abeeDailySummaryJobRepository{db: tx, testEnvironment: "test", testAppID: "abee-dev", todoStatusSendTime: "08:30"}
	candidate := AbeeDailyChatCandidate{ChatID: "oc_plain", Scope: "unbound", Generation: 1, JoinedAt: joined}
	check := func(label string, windowDay, at time.Time, want bool) {
		t.Helper()
		ok, err := jobs.EnqueueOrdinaryDailyChat(ctx, "test", "abee-dev", candidate, windowDay, windowDay, windowDay.AddDate(0, 0, 1), at, 5*time.Minute)
		if err != nil || ok != want {
			t.Fatalf("%s: ok=%v err=%v", label, ok, err)
		}
	}
	if ok, err := jobs.EnqueueOrdinaryDailyChat(ctx, "test", "abee-dev", candidate, day, day, day.AddDate(0, 0, 1), joined, 5*time.Minute); err == nil || ok {
		t.Fatalf("unfinished day enqueued: ok=%v err=%v", ok, err)
	}
	check("first", day, firstSchedule, true)
	check("duplicate", day, firstSchedule, false)
	check("stale", day, firstSchedule.Add(6*time.Minute), false)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", nil, firstSchedule.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	check("left", day, firstSchedule.Add(time.Minute), false)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain"}, firstSchedule.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	check("old generation", day, firstSchedule.Add(2*time.Minute), false)
	candidate.Generation, candidate.JoinedAt = 2, firstSchedule.Add(2*time.Minute)
	secondSchedule := day.AddDate(0, 0, 2).Add(6 * time.Hour)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain"}, secondSchedule); err != nil {
		t.Fatal(err)
	}
	check("rejoined next day", day.AddDate(0, 0, 1), secondSchedule, true)
	if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', state_snapshot = '[{"key":"old","title":"old","summary":"old","change":"new"}]'::jsonb WHERE chat_id = 'oc_plain' AND membership_generation = 1`).Error; err != nil {
		t.Fatal(err)
	}
	nextJob := AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_plain", LocalDate: day.AddDate(0, 0, 2), RunKind: "daily",
		GroupScope: "unbound", MembershipGeneration: 2, MembershipJoinedAt: &candidate.JoinedAt}
	if prior, err := jobs.LatestPublishedOrdinaryItems(ctx, nextJob); err != nil || string(prior) != "[]" {
		t.Fatalf("rejoined generation inherited old state: prior=%s err=%v", prior, err)
	}
	if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', state_snapshot = '[{"key":"new","title":"new","summary":"new","change":"new"}]'::jsonb WHERE chat_id = 'oc_plain' AND membership_generation = 2`).Error; err != nil {
		t.Fatal(err)
	}
	if prior, err := jobs.LatestPublishedOrdinaryItems(ctx, nextJob); err != nil || !strings.Contains(string(prior), `"key": "new"`) || strings.Contains(string(prior), `"key": "old"`) {
		t.Fatalf("same generation baseline missing: prior=%s err=%v", prior, err)
	}
	var count int64
	if err := tx.Table("lark_abee_daily_summary_jobs").Where("environment = ? AND app_id = ? AND chat_id = ?", "test", "abee-dev", "oc_plain").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("generation jobs: count=%d err=%v", count, err)
	}
	if err := tx.Exec(`INSERT INTO lark_chat_bindings (chat_id, object_type, bind_source) VALUES ('oc_plain', 'requirement', 'auto')`).Error; err != nil {
		t.Fatal(err)
	}
	thirdSchedule := day.AddDate(0, 0, 3).Add(6 * time.Hour)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain"}, thirdSchedule); err != nil {
		t.Fatal(err)
	}
	if ok, err := jobs.EnqueueOrdinaryDailyChat(ctx, "test", "abee-dev", candidate,
		day.AddDate(0, 0, 2), day.AddDate(0, 0, 2), day.AddDate(0, 0, 3), thirdSchedule, 5*time.Minute); err != nil || ok {
		t.Fatalf("auto-bound group enqueued as ordinary: ok=%v err=%v", ok, err)
	}
	legacy := AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_plain", LocalDate: day,
		RunKind: "daily", WindowStart: day, WindowEnd: day.AddDate(0, 0, 1)}
	if ok, err := jobs.Enqueue(ctx, legacy); err != nil || !ok {
		t.Fatalf("legacy auto job broken by generation key: ok=%v err=%v", ok, err)
	}
	if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', state_snapshot = '[{"key":"auto","title":"auto","summary":"auto","change":"new"}]'::jsonb WHERE chat_id = 'oc_plain' AND membership_generation = 0`).Error; err != nil {
		t.Fatal(err)
	}
	legacy.LocalDate = day.AddDate(0, 0, 1)
	if prior, err := jobs.LatestPublishedItems(ctx, legacy); err != nil || !strings.Contains(string(prior), `"key": "auto"`) || strings.Contains(string(prior), `"key": "old"`) {
		t.Fatalf("auto baseline inherited ordinary state: prior=%s err=%v", prior, err)
	}
}
