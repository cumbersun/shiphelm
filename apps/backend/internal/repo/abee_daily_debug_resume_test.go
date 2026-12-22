package repo

import (
	"context"
	"github.com/google/uuid"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeDailyTwoPhaseIntegrationDebugRecoveryExactScope(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	if err := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	start := now.Add(-time.Hour)
	end := start.Add(10 * time.Minute)
	scope := AbeeDailySummaryJob{Environment: "test", AppID: "app", RunKind: "debug", DebugRunID: "req6493-restart", WindowStart: start, WindowEnd: end}
	target := uuid.NewString()
	exhausted := uuid.NewString()
	type row struct {
		id, env, app, chat, run, status string
		begin                           time.Time
		attempt                         int
		lock                            time.Time
	}
	rows := []row{
		{target, "test", "app", "oc_target", scope.DebugRunID, "CLAIMED", start, 1, now.Add(-time.Minute)},
		{uuid.NewString(), "prod", "app", "oc_target", scope.DebugRunID, "PENDING", start, 0, now},
		{exhausted, "test", "other", "oc_target", scope.DebugRunID, "CLAIMED", start, 4, now.Add(-time.Minute)},
		{uuid.NewString(), "test", "app", "oc_other", scope.DebugRunID, "PENDING", start, 0, now},
		{uuid.NewString(), "test", "app", "oc_target", "other-run", "PENDING", start, 0, now},
		{uuid.NewString(), "test", "app", "oc_second", scope.DebugRunID, "PENDING", start.Add(-time.Minute), 0, now},
		{uuid.NewString(), "test", "app", "oc_live", scope.DebugRunID, "CLAIMED", start, 1, now.Add(time.Hour)},
		{uuid.NewString(), "test", "app", "oc_ready", scope.DebugRunID, "READY_TO_SEND", start, 1, now},
	}
	for _, r := range rows {
		var locked any
		if r.status == "CLAIMED" {
			locked = r.lock
		}
		if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status,attempt_count,locked_until,available_at) VALUES(?::uuid,?,?,?,?, 'debug',?,?,?,?,?,?,?)`, r.id, r.env, r.app, r.chat, now.Format(time.DateOnly), r.run, r.begin, end, r.status, r.attempt, locked, now.Add(-time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := &abeeDailySummaryJobRepository{db: db}
	jobs, err := store.ClaimDebugWindow(context.Background(), scope, []string{"oc_target", "oc_second", "oc_live", "oc_ready"}, 10, 300)
	if err != nil || len(jobs) != 1 || jobs[0].ID != target || jobs[0].AttemptCount != 2 {
		t.Fatalf("wrong recovered jobs=%+v err=%v", jobs, err)
	}
	var state string
	db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, exhausted).Scan(&state)
	if state != "CLAIMED" {
		t.Fatalf("recovery mutated another app's exhausted job: %s", state)
	}
	for _, chats := range [][]string{nil, {"oc_target", "oc_target"}, {"not-a-chat"}} {
		if _, err := store.ClaimDebugWindow(context.Background(), scope, chats, 1, 300); err == nil {
			t.Fatal("invalid recovery scope accepted")
		}
	}
}

func TestAbeeDailyTwoPhaseIntegrationInterruptedClaimCannotResetStagedDraft(t *testing.T) {
	db, r, j, d := dailyTwoPhaseFixture(t)
	if err := r.StageDraft(context.Background(), j, d, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	jobs := &abeeDailySummaryJobRepository{db: db}
	ok, err := jobs.ReleaseInterruptedClaim(context.Background(), j)
	if err != nil || ok {
		t.Fatalf("staged draft reset by stale claim: ok=%t err=%v", ok, err)
	}
	var status string
	db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&status)
	if status != "READY_TO_SEND" {
		t.Fatalf("draft state regressed: %s", status)
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestAbeeDailyTwoPhaseIntegrationInterruptedClaimRequiresNoIntentAndCurrentAttempt(t *testing.T) {
	for _, mode := range []string{"owned", "intent", "stale", "expired"} {
		t.Run(mode, func(t *testing.T) {
			db, _, j, _ := dailyTwoPhaseFixture(t)
			store := &abeeDailySummaryJobRepository{db: db}
			if mode == "intent" {
				if err := db.Exec(`INSERT INTO lark_abee_daily_summary_send_intents(job_id,chat_id,intent_id,content,content_hash)VALUES(?::uuid,?,?::uuid,'{}',?)`, j.ID, j.ChatID, uuid.NewString(), strings.Repeat("a", 64)).Error; err != nil {
					t.Fatal(err)
				}
			}
			if mode == "stale" {
				j.AttemptCount++
			}
			if mode == "expired" {
				db.Exec(`UPDATE lark_abee_daily_summary_jobs SET locked_until=now()-interval '1 second' WHERE id=?::uuid`, j.ID)
			}
			ok, err := store.ReleaseInterruptedClaim(context.Background(), j)
			if err != nil || ok != (mode == "owned") {
				t.Fatalf("mode=%s released=%t err=%v", mode, ok, err)
			}
		})
	}
}

func TestAbeeDailyTwoPhaseIntegrationLastAttemptSurvivesGracefulInterruptions(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	if err := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET attempt_count=4,run_kind='debug',debug_run_id='interrupted-budget',available_at=now() WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	j.AttemptCount = 4
	first := j
	store := &abeeDailySummaryJobRepository{db: db}
	for want := 5; want <= 6; want++ {
		if ok, err := store.ReleaseInterruptedClaim(context.Background(), j); err != nil || !ok {
			t.Fatalf("release current claim: %v %v", ok, err)
		}
		next, err := store.ClaimDebug(context.Background(), "interrupted-budget", 1, 300)
		if err != nil || len(next) != 1 || next[0].ID != j.ID || next[0].AttemptCount != want || next[0].InterruptionCount != want-4 {
			t.Fatalf("graceful interruption consumed remaining failure budget: want generation=%d jobs=%+v err=%v", want, next, err)
		}
		j = next[0]
		if ok, err := store.ReleaseInterruptedClaim(context.Background(), first); err != nil || ok {
			t.Fatalf("old generation released successor: %v %v", ok, err)
		}
		if ok, err := store.SetPhase(context.Background(), first, "GENERATING"); err != nil || ok {
			t.Fatalf("old generation changed successor: %v %v", ok, err)
		}
	}
	if ok, err := store.Finish(context.Background(), j, "RETRYABLE", time.Now(), "PROCESSING_ERROR"); err != nil || !ok {
		t.Fatalf("finish real fourth failure: %v %v", ok, err)
	}
	var status string
	if err := db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&status).Error; err != nil || status != "FAILED_FINAL" {
		t.Fatalf("actual failures became unbounded: status=%s err=%v", status, err)
	}
	// Re-applying the deployment migration retains high generations and terminal state.
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_interruption_budget.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Exec(string(migration)).Error; err != nil {
			t.Fatal(err)
		}
	}
	var persisted AbeeDailySummaryJob
	if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&persisted).Error; err != nil || persisted.AttemptCount != 6 || persisted.InterruptionCount != 2 || persisted.Status != "FAILED_FINAL" {
		t.Fatalf("idempotent migration altered history: %+v err=%v", persisted, err)
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestAbeeDailyTwoPhaseIntegrationInterruptionMigrationLockIsBounded(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_interruption_budget.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`SELECT id FROM lark_abee_daily_summary_jobs WHERE id=?::uuid FOR UPDATE`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := db.Exec(string(migration)).Error; err == nil {
		t.Fatal("migration ignored active-table lock")
	}
	if time.Since(started) > 5*time.Second {
		t.Fatal("migration lock wait unbounded")
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	var got AbeeDailySummaryJob
	if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&got).Error; err != nil || got.AttemptCount != 1 || got.InterruptionCount != 0 || got.Status != "CLAIMED" {
		t.Fatalf("failed migration altered active job: %+v err=%v", got, err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatalf("migration cannot resume after lock released: %v", err)
	}
}
