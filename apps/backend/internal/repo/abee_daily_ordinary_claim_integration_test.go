package repo

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestAbeeDailyOrdinaryClaimNeedsSameGenerationCoverageAndCancelsDeparture(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	for _, path := range []string{
		"../../sql/migrations/add_lark_abee_daily_summary_jobs.sql", "../../sql/migrations/add_lark_abee_daily_interruption_budget.sql",
		"../../sql/migrations/add_lark_abee_group_memberships.sql",
		"../../sql/migrations/add_lark_abee_daily_ordinary_job_scope.sql",
		"../../sql/migrations/add_lark_abee_daily_ordinary_thread_coverage.sql",
	} {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec(string(contents)).Error; err != nil {
			t.Fatalf("migration %s: %v", path, err)
		}
	}
	if err := tx.Exec(`CREATE TEMP TABLE lark_chat_bindings (chat_id text, object_type text, bind_source text, deleted_at timestamptz) ON COMMIT DROP`).Error; err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("UTC+8", 8*3600)
	now := time.Now().In(zone).Add(-10 * time.Second).Truncate(time.Second)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone).AddDate(0, 0, -1)
	joined := day.Add(8 * time.Hour)
	ctx := context.Background()
	members := NewAbeeGroupMembershipRepository(tx)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain", "oc_bound"}, joined); err != nil {
		t.Fatal(err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain", "oc_bound"}, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	jobs := &abeeDailySummaryJobRepository{db: tx, testEnvironment: "test", testAppID: "abee-dev", testChatID: "oc_plain", todoStatusSendTime: "08:30"}
	candidate := AbeeDailyChatCandidate{ChatID: "oc_plain", Scope: "unbound", Generation: 1, JoinedAt: joined}
	if ok, err := jobs.EnqueueOrdinaryDailyChat(ctx, "test", "abee-dev", candidate, day, day, day.AddDate(0, 0, 1), now, 5*time.Minute); err != nil || !ok {
		t.Fatalf("enqueue: ok=%v err=%v", ok, err)
	}
	if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at = now() - interval '1 minute' WHERE chat_id = 'oc_plain'`).Error; err != nil {
		t.Fatal(err)
	}
	if pending, err := jobs.ListOrdinaryBackfillJobs(ctx, "test", "abee-dev", []string{"oc_plain"}, 2, 5*time.Minute); err != nil || len(pending) != 1 || pending[0].ChatID != "oc_plain" {
		t.Fatalf("ordinary prefill candidates: jobs=%+v err=%v", pending, err)
	}
	claim := func(maxAge time.Duration) []AbeeDailySummaryJob {
		t.Helper()
		rows, err := jobs.ClaimOrdinaryDailyJobs(ctx, "test", "abee-dev", 1, 300, maxAge)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := claim(time.Second); len(rows) != 0 {
		t.Fatalf("stale snapshot claimed: %+v", rows)
	}
	if rows := claim(5 * time.Minute); len(rows) != 0 {
		t.Fatalf("missing topic coverage claimed: %+v", rows)
	}
	plainJob := AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined, WindowEnd: day.AddDate(0, 0, 1)}
	if cursor, err := jobs.OrdinaryThreadCursor(ctx, plainJob); err != nil || !cursor.Equal(joined) {
		t.Fatalf("initial ordinary topic cursor=%v err=%v", cursor, err)
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, plainJob, joined, joined.Add(time.Minute), nil, time.Second); err == nil {
		t.Fatal("stale membership snapshot advanced topic coverage")
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, plainJob, joined.Add(time.Minute), joined.Add(2*time.Minute), nil, 5*time.Minute); err == nil {
		t.Fatal("gap before first page was accepted")
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, plainJob, joined, joined.Add(time.Minute), []string{"omt_old"}, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if cursor, err := jobs.OrdinaryThreadCursor(ctx, plainJob); err != nil || !cursor.Equal(joined.Add(time.Minute)) {
		t.Fatalf("advanced ordinary topic cursor=%v err=%v", cursor, err)
	}
	if rows := claim(5 * time.Minute); len(rows) != 0 {
		t.Fatalf("partial topic coverage claimed: %+v", rows)
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, plainJob, joined.Add(2*time.Minute), day.AddDate(0, 0, 1), nil, 5*time.Minute); err == nil {
		t.Fatal("coverage gap was accepted")
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, plainJob, joined.Add(time.Minute), day.AddDate(0, 0, 1), []string{"omt_new"}, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if pending, err := jobs.ListOrdinaryBackfillJobs(ctx, "test", "abee-dev", []string{"oc_plain"}, 2, 5*time.Minute); err != nil || len(pending) != 0 {
		t.Fatalf("complete job remained in prefill queue: jobs=%+v err=%v", pending, err)
	}
	known, err := jobs.OrdinaryKnownThreadIDs(ctx, plainJob)
	if err != nil || len(known) != 2 || known[0] != "omt_new" || known[1] != "omt_old" {
		t.Fatalf("generation-scoped topic index: ids=%v err=%v", known, err)
	}
	rows := claim(5 * time.Minute)
	if len(rows) != 1 || rows[0].GroupScope != "unbound" || rows[0].MembershipGeneration != 1 || rows[0].MembershipJoinedAt == nil || !rows[0].MembershipJoinedAt.Equal(joined) {
		t.Fatalf("wrong claim: %+v", rows)
	}
	if qualified, err := jobs.OrdinaryDailyJobQualified(ctx, rows[0], 5*time.Minute); err != nil || !qualified {
		t.Fatalf("claimed ordinary job not qualified: qualified=%v err=%v", qualified, err)
	}
	if rows := claim(5 * time.Minute); len(rows) != 0 {
		t.Fatalf("claimed twice: %+v", rows)
	}
	// Graceful releases also preserve the last processing attempt in ordinary groups.
	if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET attempt_count=4 WHERE id=?::uuid`, rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	rows[0].AttemptCount = 4
	oldClaim := rows[0]
	for generation := 5; generation <= 6; generation++ {
		if ok, err := jobs.ReleaseInterruptedClaim(ctx, rows[0]); err != nil || !ok {
			t.Fatalf("ordinary interrupted release: %v %v", ok, err)
		}
		rows = claim(5 * time.Minute)
		if len(rows) != 1 || rows[0].AttemptCount != generation || rows[0].InterruptionCount != generation-4 {
			t.Fatalf("ordinary shutdown exhausted processing budget: %+v", rows)
		}
		if ok, err := jobs.ExtendLease(ctx, oldClaim, 300); err != nil || ok {
			t.Fatalf("stale ordinary generation renewed successor: %v %v", ok, err)
		}
	}
	boundJobs := &abeeDailySummaryJobRepository{db: tx, testEnvironment: "test", testAppID: "abee-dev", testChatID: "oc_bound", todoStatusSendTime: "08:30"}
	boundCandidate := AbeeDailyChatCandidate{ChatID: "oc_bound", Scope: "unbound", Generation: 1, JoinedAt: joined}
	if ok, err := boundJobs.EnqueueOrdinaryDailyChat(ctx, "test", "abee-dev", boundCandidate, day, day, day.AddDate(0, 0, 1), now, 5*time.Minute); err != nil || !ok {
		t.Fatalf("enqueue bound candidate: ok=%v err=%v", ok, err)
	}
	if err := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at = now() - interval '1 minute' WHERE chat_id = 'oc_bound'`).Error; err != nil {
		t.Fatal(err)
	}
	boundJob := plainJob
	boundJob.ChatID = "oc_bound"
	if err := boundJobs.AdvanceOrdinaryThreadCoverage(ctx, boundJob, joined, day.AddDate(0, 0, 1), []string{"omt_bound"}, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`INSERT INTO lark_chat_bindings (chat_id, object_type, bind_source) VALUES ('oc_bound', 'requirement', 'auto')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := boundJobs.AdvanceOrdinaryThreadCoverage(ctx, boundJob, joined, day.AddDate(0, 0, 1), nil, 5*time.Minute); err == nil {
		t.Fatal("bound group advanced ordinary topic coverage")
	}
	if rows, err := boundJobs.ClaimOrdinaryDailyJobs(ctx, "test", "abee-dev", 1, 300, 5*time.Minute); err != nil || len(rows) != 0 {
		t.Fatalf("bound group claimed: rows=%+v err=%v", rows, err)
	}
	if cancelled, err := boundJobs.CancelInvalidOrdinaryDailyJobs(ctx, "test", "abee-dev", 5*time.Minute); err != nil || cancelled != 1 {
		t.Fatalf("bound job not cancelled: count=%d err=%v", cancelled, err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", nil, now); err != nil {
		t.Fatal(err)
	}
	cancelled, err := jobs.CancelInvalidOrdinaryDailyJobs(ctx, "test", "abee-dev", 5*time.Minute)
	if err != nil || cancelled != 1 {
		t.Fatalf("departure cancellation count=%d err=%v", cancelled, err)
	}
	if rows := claim(5 * time.Minute); len(rows) != 0 {
		t.Fatalf("departed group claimed: %+v", rows)
	}
	if qualified, err := jobs.OrdinaryDailyJobQualified(ctx, rows[0], 5*time.Minute); err != nil || qualified {
		t.Fatalf("departed ordinary job still qualified: qualified=%v err=%v", qualified, err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", "abee-dev", []string{"oc_plain"}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var oldJob struct {
		Status string
	}
	if err := tx.Raw(`SELECT status FROM lark_abee_daily_summary_jobs
		WHERE chat_id = 'oc_plain' AND membership_generation = 1`).Scan(&oldJob).Error; err != nil {
		t.Fatal(err)
	}
	if oldJob.Status != "CANCELLED" {
		t.Fatalf("rejoin revived old generation job: %+v", oldJob)
	}
	if rows := claim(5 * time.Minute); len(rows) != 0 {
		t.Fatalf("rejoined group claimed old job: %+v", rows)
	}
	status, err := members.Status(ctx, "test", "abee-dev", "oc_plain", time.Now(), 5*time.Minute)
	if err != nil || status.State != AbeeGroupJoined || status.Generation != 2 {
		t.Fatalf("rejoin generation: status=%+v err=%v", status, err)
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, plainJob, joined, day.AddDate(0, 0, 1), nil, 5*time.Minute); err == nil {
		t.Fatal("old generation topic index advanced after rejoin")
	}
}
