package repo

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAbeeDailyTwoPhaseIntegrationRepairConcurrentGrantOnlyOneWins(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	now := time.Now().UTC()
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='repair-campaign',window_start=?,window_end=?,status='FAILED_FINAL',attempt_count=4,locked_until=NULL,last_error_code='PROCESSING_ERROR' WHERE id=?::uuid`, now.Add(-time.Hour), now.Add(-50*time.Minute), j.ID).Error; err != nil {
		t.Fatal(err)
	}
	scope := AbeeDailyDebugRepairScope{Environment: "test", AppID: j.AppID, ChatID: j.ChatID, Campaign: "repair-campaign", Start: now.Add(-2 * time.Hour), End: now.Add(time.Hour)}
	store := NewAbeeDailyDebugRepairRepository(db)
	preview, err := store.Load(context.Background(), scope, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan bool, 8)
	errors := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, err := store.Grant(context.Background(), scope, preview)
			results <- ok
			errors <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errors)
	winners := 0
	for ok := range results {
		if ok {
			winners++
		}
	}
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("same preview granted %d times", winners)
	}
	var current AbeeDailySummaryJob
	if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&current).Error; err != nil || current.Status != "RETRYABLE" || current.AttemptCount != 4 || current.InterruptionCount != 0 {
		t.Fatalf("concurrent grant changed execution history: %+v %v", current, err)
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestAbeeDailyTwoPhaseIntegrationRepairGrantPreservesGenerationCounter(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	if err := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='repair-test',status='RETRYABLE',attempt_count=4,locked_until=NULL,available_at=now(),last_error_code='TEST_REPAIR_GRANTED' WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	store := &abeeDailySummaryJobRepository{db: db}
	jobs, err := store.ClaimDebug(context.Background(), "repair-test", 1, 300)
	if err != nil || len(jobs) != 1 || jobs[0].ID != j.ID || jobs[0].AttemptCount != 5 {
		t.Fatalf("explicit repair failed to reach normal worker without reset: jobs=%+v err=%v", jobs, err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationRepairGrantPreservesDeliveryCounter(t *testing.T) {
	db, r, j, d := dailyTwoPhaseFixture(t)
	if err := r.StageDraft(context.Background(), j, d, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='repair-test',delivery_attempt_count=4,last_error_code='TEST_REPAIR_GRANTED' WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	r.debugMode = true
	r.debugRunID = "repair-test"
	claim, err := r.ClaimDraft(context.Background())
	if err != nil || claim == nil || claim.Job.ID != j.ID || claim.Attempt != 5 {
		t.Fatalf("explicit repair failed to reach draft worker without reset: claim=%+v err=%v", claim, err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationRepairCycleHasFourAdditionalFailuresOnly(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	if err := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='repair-test',status='RETRYABLE',attempt_count=4,locked_until=NULL,available_at=now(),last_error_code='TEST_REPAIR_GRANTED' WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	store := &abeeDailySummaryJobRepository{db: db}
	for want := 5; want <= 8; want++ {
		jobs, err := store.ClaimDebug(context.Background(), "repair-test", 1, 300)
		if err != nil || len(jobs) != 1 || jobs[0].AttemptCount != want {
			t.Fatalf("attempt %d: jobs=%+v err=%v", want, jobs, err)
		}
		if ok, err := store.Finish(context.Background(), jobs[0], "RETRYABLE", time.Now().Add(-time.Second), "PROCESSING_ERROR"); err != nil || !ok {
			t.Fatalf("finish repair attempt %d: %v/%v", want, ok, err)
		}
	}
	jobs, err := store.ClaimDebug(context.Background(), "repair-test", 1, 300)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("repair cycle became unbounded: %+v %v", jobs, err)
	}
	var row AbeeDailySummaryJob
	if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&row).Error; err != nil || row.Status != "FAILED_FINAL" || row.AttemptCount != 8 || row.InterruptionCount != 0 {
		t.Fatalf("repair erased counters or terminal evidence: %+v %v", row, err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationRepairPreviewGrantCompareAndSet(t *testing.T) {
	for _, mode := range []string{"valid", "stale", "intent", "prod", "expired", "exhausted", "unknown", "sent"} {
		t.Run(mode, func(t *testing.T) {
			db, _, j, _ := dailyTwoPhaseFixture(t)
			now := time.Now().UTC()
			start := now.Add(-time.Hour)
			end := start.Add(10 * time.Minute)
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='repair-campaign-20261030-0000',window_start=?,window_end=?,status='FAILED_FINAL',attempt_count=4,locked_until=NULL,last_error_code='PROCESSING_ERROR' WHERE id=?::uuid`, start, end, j.ID).Error; err != nil {
				t.Fatal(err)
			}
			scope := AbeeDailyDebugRepairScope{Environment: "test", AppID: j.AppID, ChatID: j.ChatID, Campaign: "repair-campaign", Start: now.Add(-2 * time.Hour), End: now.Add(time.Hour)}
			store := NewAbeeDailyDebugRepairRepository(db)
			preview, err := store.Load(context.Background(), scope, j.ID)
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			switch mode {
			case "stale":
				db.Exec(`UPDATE lark_abee_daily_summary_jobs SET updated_at=clock_timestamp() WHERE id=?::uuid`, j.ID)
			case "intent":
				db.Exec(`INSERT INTO lark_abee_daily_summary_send_intents(job_id,chat_id,intent_id,content,content_hash) VALUES(?::uuid,?,?::uuid,'{}',?)`, j.ID, j.ChatID, j.ID, strings.Repeat("a", 64))
			case "prod":
				scope.Environment = "prod"
			case "expired":
				scope.End = now.Add(-time.Second)
			case "exhausted":
				preview.Job.AttemptCount = 8
			case "unknown":
				db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='SEND_UNKNOWN' WHERE id=?::uuid`, j.ID)
			case "sent":
				db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='SENT' WHERE id=?::uuid`, j.ID)
			}
			applied, err := store.Grant(context.Background(), scope, preview)
			if mode == "valid" {
				if err != nil || !applied {
					t.Fatalf("valid grant: %v/%v", applied, err)
				}
				again, e := store.Grant(context.Background(), scope, preview)
				if e != nil || again {
					t.Fatalf("same preview applied twice: %v/%v", again, e)
				}
			} else if applied {
				t.Fatalf("unsafe %s grant applied", mode)
			}
			var attempts int
			db.Raw(`SELECT attempt_count FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&attempts)
			if attempts != 4 {
				t.Fatalf("grant reset or fabricated execution: %d", attempts)
			}
		})
	}
}

func TestDailyRepairBudgetDoesNotLeakToFormalOrProd(t *testing.T) {
	for _, j := range []AbeeDailySummaryJob{{Environment: "prod", RunKind: "debug", LastErrorCode: "TEST_REPAIR_GRANTED"}, {Environment: "test", RunKind: "daily", LastErrorCode: "TEST_REPAIR_GRANTED"}, {Environment: "test", RunKind: "debug", LastErrorCode: "TESTXREPAIR_GRANTED"}} {
		if dailyJobAttemptLimit(j) != 4 {
			t.Fatalf("repair budget escaped exact test/debug scope: %+v", j)
		}
	}
}

func TestAbeeDailyTwoPhaseIntegrationRepairDeliveryCycleRemainsBounded(t *testing.T) {
	db, r, j, d := dailyTwoPhaseFixture(t)
	if err := r.StageDraft(context.Background(), j, d, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='repair-test',delivery_attempt_count=4,last_error_code='TEST_REPAIR_GRANTED' WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	r.debugMode = true
	r.debugRunID = "repair-test"
	for want := 5; want <= 8; want++ {
		c, err := r.ClaimDraft(context.Background())
		if err != nil || c == nil || c.Attempt != want {
			t.Fatalf("delivery repair %d: %+v %v", want, c, err)
		}
		if err := r.RetryDraft(context.Background(), *c, "DELIVERY_PRECHECK_FAILED"); err != nil {
			t.Fatal(err)
		}
		db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 second' WHERE id=?::uuid`, j.ID)
	}
	c, err := r.ClaimDraft(context.Background())
	if err != nil || c != nil {
		t.Fatalf("delivery repair exceeded bound: %+v %v", c, err)
	}
	var row struct {
		Status   string
		Attempts int `gorm:"column:delivery_attempt_count"`
	}
	db.Raw(`SELECT status,delivery_attempt_count FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&row)
	if row.Status != "FAILED_FINAL" || row.Attempts != 8 {
		t.Fatalf("delivery failure history reset: %+v", row)
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestAbeeDailyTwoPhaseIntegrationRepairSQLScopeIsLiteral(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, v := range []struct {
		env, kind, code string
		want            bool
	}{{"test", "debug", "TEST_REPAIR_GRANTED", true}, {"prod", "debug", "TEST_REPAIR_GRANTED", false}, {"test", "daily", "TEST_REPAIR_GRANTED", false}, {"test", "debug", "TESTXREPAIR_GRANTED", false}} {
		var ok bool
		q := `SELECT ` + dailyTestRepairAllowanceSQL("j", "j.attempt_count") + ` FROM (SELECT ?::text AS environment,?::text AS run_kind,?::text AS last_error_code,4::integer AS attempt_count) j`
		if err := db.Raw(q, v.env, v.kind, v.code).Scan(&ok).Error; err != nil || ok != v.want {
			t.Fatalf("SQL repair scope %s/%s/%s: %v %v", v.env, v.kind, v.code, ok, err)
		}
	}
}
