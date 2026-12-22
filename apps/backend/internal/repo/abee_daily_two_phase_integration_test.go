package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only an explicitly configured disposable localhost PostgreSQL URL is allowed.
// Each test creates its own schema; concurrent claims use separate connections.
func dailyTwoPhaseIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable localhost PostgreSQL URL not configured")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") {
		t.Fatal("two-phase integration tests require a disposable localhost PostgreSQL URL")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	admin, err := gorm.Open(postgres.Open(dsn), cfg)
	if err != nil {
		t.Fatal("cannot connect to disposable PostgreSQL")
	}
	schema := "abee_two_phase_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
		if sqlDB, err := admin.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), cfg)
	if err != nil {
		t.Fatal("cannot open isolated schema")
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, name := range []string{"add_lark_abee_daily_summary_jobs.sql", "add_lark_abee_daily_interruption_budget.sql", "add_lark_abee_daily_summary_send_intents.sql", "add_lark_abee_daily_summary_state_snapshot.sql", "add_lark_abee_daily_summary_no_publish_reason.sql", "add_lark_abee_daily_summary_queued_delivery.sql", "add_lark_abee_daily_ordinary_job_scope.sql", "add_lark_abee_daily_summary_todo_status.sql", "add_lark_abee_daily_two_phase_drafts.sql", "add_lark_abee_daily_object_status.sql", "add_lark_abee_group_memberships.sql", "add_lark_abee_daily_ordinary_thread_coverage.sql", "add_lark_abee_daily_ordinary_debug_delivery.sql"} {
		b, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(b)).Error; err != nil {
			t.Fatalf("migration %s: %v", name, err)
		}
	}
	if err := db.Exec(`CREATE TABLE lark_chat_bindings (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), object_id uuid NOT NULL DEFAULT gen_random_uuid(), chat_id text NOT NULL, object_type text NOT NULL DEFAULT 'requirement', bind_source text NOT NULL DEFAULT 'auto', created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func dailyTwoPhaseFixture(t *testing.T) (*gorm.DB, *abeeDailyQueuedDeliveryRepository, AbeeDailySummaryJob, AbeeDailyDeliveryDraft) {
	t.Helper()
	db := dailyTwoPhaseIntegrationDB(t)
	day := time.Date(2026, 10, 20, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	job := AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "isolated-app", ChatID: "oc_isolated", RunKind: "daily", LocalDate: day, WindowStart: day, WindowEnd: day.AddDate(0, 0, 1), AttemptCount: 1}
	if err := db.Exec(`INSERT INTO lark_chat_bindings (chat_id) VALUES (?)`, job.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs (id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,status,attempt_count,locked_until) VALUES (?::uuid,?,?,?,?,?,?,?,'CLAIMED',1,now()+interval '1 hour')`, job.ID, job.Environment, job.AppID, job.ChatID, day.Format(time.DateOnly), job.RunKind, job.WindowStart, job.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	draft := AbeeDailyDeliveryDraft{Version: 1, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[{"key":"k","title":"report","change":"new","summary":"drafted"}]`)}
	return db, &abeeDailyQueuedDeliveryRepository{db: db, environment: job.Environment, appID: job.AppID, chatID: job.ChatID}, job, draft
}

func dailyTwoPhaseClaim(t *testing.T, r *abeeDailyQueuedDeliveryRepository, job AbeeDailySummaryJob, draft AbeeDailyDeliveryDraft) *AbeeDailyDraftClaim {
	t.Helper()
	if err := r.StageDraft(context.Background(), job, draft, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	c, err := r.ClaimDraft(context.Background())
	if err != nil || c == nil {
		t.Fatalf("claim: present=%v err=%v", c != nil, err)
	}
	return c
}

func dailyTwoPhaseNoIntent(t *testing.T, db *gorm.DB) {
	t.Helper()
	var n int64
	if err := db.Table("lark_abee_daily_summary_send_intents").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("unexpected intents: %d", n)
	}
}

func TestAbeeDailyTwoPhaseIntegrationChangedBodyPreservesPublishedStateAndSourceAudit(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	draft.Version = 2
	draft.PreviousStateSnapshot = json.RawMessage(`[{"key":"old","title":"old","change":"new","summary":"previously published"}]`)
	draft.BodySourcesComplete = true
	draft.BodySources = []AbeeDailyBodySource{{MessageID: "om_body", ChatID: job.ChatID, Version: strings.Repeat("a", 64)}}
	c := dailyTwoPhaseClaim(t, r, job, draft)
	if _, err := r.FreezeDraft(context.Background(), *c, `{"elements":[]}`, []byte(`[]`), time.Now().UTC(), ""); err == nil {
		t.Fatal("discussion froze without source audit")
	}
	dailyTwoPhaseNoIntent(t, db)
	c.DiscardDiscussionState = true
	c.BodySourceCheck = &AbeeDailyBodySourceCheck{Outcome: "changed", Expected: 1, Checked: 1, CheckedAt: time.Now().UTC()}
	checked := time.Now().UTC()
	frozen, err := r.FreezeDraft(context.Background(), *c, `{"elements":[{"text":{"content":"原消息已变化，讨论正文未发布"}}]}`, []byte(`[]`), checked, "")
	if err != nil || frozen == nil {
		t.Fatalf("freeze changed body: %v", err)
	}
	var row struct {
		State json.RawMessage
		Draft json.RawMessage
	}
	if err = db.Raw(`SELECT state_snapshot AS state,delivery_draft AS draft FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	var state []map[string]any
	if json.Unmarshal(row.State, &state) != nil || len(state) != 1 || state[0]["key"] != "old" {
		t.Fatalf("invalidated discussion advanced baseline: %s", row.State)
	}
	var stored AbeeDailyDeliveryDraft
	if json.Unmarshal(row.Draft, &stored) != nil || stored.SourceCheck == nil || stored.SourceCheck.Outcome != "changed" || stored.SourceCheck.Checked != 1 || len(stored.BodySources) != 1 {
		t.Fatal("source audit absent from frozen draft")
	}
	if string(stored.StateSnapshot) != string(draft.StateSnapshot) { // jsonb whitespace may differ; compare structurally below.
		var original, retained any
		_ = json.Unmarshal(draft.StateSnapshot, &original)
		_ = json.Unmarshal(stored.StateSnapshot, &retained)
		a, _ := json.Marshal(original)
		b, _ := json.Marshal(retained)
		if string(a) != string(b) {
			t.Fatal("original staged evidence was overwritten")
		}
	}
}

func TestAbeeDailyTwoPhaseIntegrationUnreadBodyPublishesItsOwnState(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	draft.Version = 2
	draft.PreviousStateSnapshot = json.RawMessage(`[]`)
	draft.BodySourcesComplete = true
	draft.BodySources = []AbeeDailyBodySource{{MessageID: "om_body", ChatID: job.ChatID, Version: strings.Repeat("a", 64)}}
	c := dailyTwoPhaseClaim(t, r, job, draft)
	c.BodySourceCheck = &AbeeDailyBodySourceCheck{Outcome: "unverified", Expected: 1, UnreadMessageIDs: []string{"om_body"}, CheckedAt: time.Now().UTC()}
	c.DiscardDiscussionState = true
	if _, err := r.FreezeDraft(context.Background(), *c, `{"elements":[]}`, []byte(`[]`), time.Now().UTC(), ""); err == nil {
		t.Fatal("published unread discussion must keep its own state")
	}
	c.DiscardDiscussionState = false
	if frozen, err := r.FreezeDraft(context.Background(), *c, `{"elements":[{"text":{"content":"总结（发送前未能再次核对原消息）"}}]}`, []byte(`[]`), time.Now().UTC(), ""); err != nil || frozen == nil {
		t.Fatalf("freeze unread body: %v", err)
	}
	var row struct {
		State json.RawMessage
		Draft json.RawMessage
	}
	if err := db.Raw(`SELECT state_snapshot AS state,delivery_draft AS draft FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	var stored AbeeDailyDeliveryDraft
	if !strings.Contains(string(row.State), "drafted") || json.Unmarshal(row.Draft, &stored) != nil || stored.SourceCheck == nil || len(stored.SourceCheck.UnreadMessageIDs) != 1 {
		t.Fatalf("published state or source audit absent: %s", row.State)
	}
}

func TestAbeeDailyTwoPhaseIntegrationDraftIsNotPublished(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	if err := r.StageDraft(ctx, job, draft, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	dailyTwoPhaseNoIntent(t, db)
	if c, err := r.ClaimDraft(ctx); err != nil || c != nil {
		t.Fatalf("early claim=%v err=%v", c, err)
	}
	next := job
	next.LocalDate = next.LocalDate.AddDate(0, 0, 1)
	reader := &abeeDailySummaryJobRepository{db: db}
	state, err := reader.LatestPublishedItems(ctx, next)
	if err != nil || string(state) != "[]" {
		t.Fatalf("draft polluted item baseline: %s err=%v", state, err)
	}
	facts, present, err := reader.LatestPublishedTodoStatuses(ctx, next)
	if err != nil || present || len(facts) != 0 {
		t.Fatalf("draft polluted task baseline: present=%v err=%v", present, err)
	}
	var untouched bool
	if err := db.Raw(`SELECT state_snapshot='[]'::jsonb AND todo_status_snapshot IS NULL AS untouched FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&untouched).Error; err != nil || !untouched {
		t.Fatalf("draft changed final snapshots: %v", err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationConcurrentClaimAndLeaseFence(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	if err := r.StageDraft(ctx, job, draft, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	claims := make(chan *AbeeDailyDraftClaim, 8)
	errs := make(chan error, 8)
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c, err := r.ClaimDraft(ctx)
			if err != nil {
				errs <- err
			}
			if c != nil {
				claims <- c
			}
		}()
	}
	close(start)
	wg.Wait()
	close(claims)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		t.FailNow()
	}
	if len(claims) != 1 {
		t.Fatalf("concurrent winners=%d", len(claims))
	}
	old := <-claims
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET locked_until=now()-interval '1 second' WHERE id=?::uuid`, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	current, err := r.ClaimDraft(ctx)
	if err != nil || current == nil || current.LeaseID == old.LeaseID {
		t.Fatalf("reclaim failed: %v", err)
	}
	if _, err := r.FreezeDraft(ctx, *old, `{"final":true}`, []byte(`[]`), time.Now(), ""); err == nil {
		t.Fatal("expired worker froze card")
	}
	if err := r.RetryDraft(ctx, *old, "TASK_GET_FAILED"); err == nil {
		t.Fatal("expired worker released current lease")
	}
	dailyTwoPhaseNoIntent(t, db)
	if _, err := r.FreezeDraft(ctx, *current, `{"final":true}`, []byte(`[]`), time.Now(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationFreezeIsAtomicAndUnknownNotReclaimed(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	c := dailyTwoPhaseClaim(t, r, job, draft)
	todo := []byte(`[{"item_id":"` + uuid.NewString() + `","status":"done"}]`)
	content := `{"final":"fresh task facts"}`
	// Force the job update to fail after the send-intent insert, proving rollback.
	if err := db.Exec(`ALTER TABLE lark_abee_daily_summary_jobs ADD CONSTRAINT injected_freeze_failure CHECK (task_checked_at IS NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.FreezeDraft(ctx, *c, content, todo, time.Now(), ""); err == nil {
		t.Fatal("injected final-write failure not surfaced")
	}
	dailyTwoPhaseNoIntent(t, db)
	var clean bool
	if err := db.Raw(`SELECT status='READY_TO_SEND' AND state_snapshot='[]'::jsonb AND todo_status_snapshot IS NULL AND delivery_frozen_at IS NULL AS clean FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&clean).Error; err != nil || !clean {
		t.Fatalf("partial freeze escaped transaction: %v", err)
	}
	if err := db.Exec(`ALTER TABLE lark_abee_daily_summary_jobs DROP CONSTRAINT injected_freeze_failure`).Error; err != nil {
		t.Fatal(err)
	}
	frozen, err := r.FreezeDraft(ctx, *c, content, todo, time.Now(), "")
	if err != nil || frozen == nil || frozen.Content != content || frozen.IntentID != job.ID {
		t.Fatalf("freeze result=%v err=%v", frozen, err)
	}
	var exact bool
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	if err := db.Raw(`SELECT j.status='SEND_UNKNOWN' AND j.state_snapshot=?::jsonb AND j.todo_status_snapshot=?::jsonb AND j.task_checked_at IS NOT NULL AND j.delivery_frozen_at IS NOT NULL AND i.status='SEND_UNKNOWN' AND i.content=? AND i.content_hash=? AS exact FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid`, string(draft.StateSnapshot), string(todo), content, hash, job.ID).Scan(&exact).Error; err != nil || !exact {
		t.Fatalf("final content/snapshots inconsistent: %v", err)
	}
	if _, err := r.FreezeDraft(ctx, *c, content, todo, time.Now(), ""); err == nil {
		t.Fatal("duplicate freeze accepted")
	}
	if c, err := r.ClaimDraft(ctx); err != nil || c != nil {
		t.Fatalf("unknown reclaimed: %v err=%v", c, err)
	}
	next := job
	next.LocalDate = job.LocalDate.AddDate(0, 0, 1)
	reader := &abeeDailySummaryJobRepository{db: db}
	if _, present, err := reader.LatestPublishedTodoStatuses(ctx, next); err != nil || present {
		t.Fatalf("unknown published task baseline: %v", err)
	}
	if err := r.MarkSent(ctx, job.ID, "om_confirmed"); err != nil {
		t.Fatal(err)
	}
	if got, present, err := reader.LatestPublishedTodoStatuses(ctx, next); err != nil || !present || len(got) != 1 || got[0].Status != "done" {
		t.Fatalf("confirmed baseline missing: %v", err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationQuietFinalizesWithoutIntent(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	draft.BaseCard = nil
	draft.NoPublishReason = AbeeDailyNoMessages
	c := dailyTwoPhaseClaim(t, r, job, draft)
	frozen, err := r.FreezeDraft(ctx, *c, "", []byte(`[]`), time.Now(), AbeeDailyNoMessages)
	if err != nil || frozen != nil {
		t.Fatalf("quiet result=%v err=%v", frozen, err)
	}
	dailyTwoPhaseNoIntent(t, db)
	var exact bool
	if err := db.Raw(`SELECT status='NO_CHANGE' AND phase='DONE' AND state_snapshot=?::jsonb AND todo_status_snapshot='[]'::jsonb AND no_publish_reason=? AS exact FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, string(draft.StateSnapshot), AbeeDailyNoMessages, job.ID).Scan(&exact).Error; err != nil || !exact {
		t.Fatalf("quiet snapshot missing: %v", err)
	}
	if c, err := r.ClaimDraft(ctx); err != nil || c != nil {
		t.Fatalf("quiet reclaimed: %v %v", c, err)
	}
}

func TestAbeeDailyTwoPhaseIntegrationBindingChangeRejectsFreeze(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	c := dailyTwoPhaseClaim(t, r, job, draft)
	if err := db.Exec(`UPDATE lark_chat_bindings SET deleted_at=now() WHERE chat_id=?`, job.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id) VALUES (?)`, job.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.FreezeDraft(context.Background(), *c, `{"final":true}`, []byte(`[]`), time.Now(), ""); err == nil {
		t.Fatal("rebound group accepted old draft")
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestAbeeDailyTwoPhaseIntegrationQuietCannotOverrideExistingIntent(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	draft.BaseCard = nil
	draft.NoPublishReason = AbeeDailyNoMessages
	c := dailyTwoPhaseClaim(t, r, job, draft)
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_send_intents(job_id,chat_id,intent_id,content,content_hash,status) VALUES (?::uuid,?,?,?,?,'SEND_UNKNOWN')`, job.ID, job.ChatID, job.ID, `{}`, "existing").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.FreezeDraft(context.Background(), *c, "", []byte(`[]`), time.Now(), AbeeDailyNoMessages); err == nil {
		t.Fatal("quiet freeze overrode an uncertain send")
	}
}

func TestAbeeDailyTwoPhaseIntegrationOtherDebugRunDoesNotBlockDraft(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='current' WHERE id=?::uuid`, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	job.RunKind, job.DebugRunID = "debug", "current"
	r.debugMode, r.debugRunID = true, "current"
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?,?,?,?,'debug','unrelated',?,?,'PENDING')`, job.Environment, job.AppID, job.ChatID, job.LocalDate.AddDate(0, 0, -1).Format(time.DateOnly), job.WindowStart.AddDate(0, 0, -1), job.WindowStart).Error; err != nil {
		t.Fatal(err)
	}
	_ = dailyTwoPhaseClaim(t, r, job, draft)
}

func TestAbeeDailyTwoPhaseIntegrationDisplayFactsPersistThroughClaim(t *testing.T) {
	_, r, job, draft := dailyTwoPhaseFixture(t)
	draft.Version = 2
	draft.PreviousStateSnapshot = json.RawMessage(`[]`)
	draft.BodySourcesComplete = true
	draft.BodySources = []AbeeDailyBodySource{{MessageID: "om_source", ChatID: job.ChatID, Version: strings.Repeat("a", 64)}}
	draft.DisplayFacts = []AbeeDailyDisplayFact{{Key: "scope", Category: "important_change", Title: "范围", Conclusion: "仅本期范围。", SourceMessageIDs: []string{"om_source"}, SyncedMessageID: "om_source", SourceURL: "https://applink.larksuite.com/client/chat/open?openChatId=" + job.ChatID + "&position=2978", SyncedAt: job.WindowStart.Add(time.Hour)}}
	draft.DisplayFacts[0].ObjectType = "requirement"
	draft.DisplayFacts[0].ObjectID = "11111111-1111-4111-8111-111111111111"
	c := dailyTwoPhaseClaim(t, r, job, draft)
	if c.Draft.DisplayFacts[0].ObjectID != draft.DisplayFacts[0].ObjectID || c.Draft.DisplayFacts[0].ObjectType != "requirement" {
		t.Fatal("verified typed identity lost after persisted draft claim")
	}
	if len(c.Draft.DisplayFacts) != 1 || c.Draft.DisplayFacts[0].Conclusion != "仅本期范围。" || c.Draft.DisplayFacts[0].SourceURL != draft.DisplayFacts[0].SourceURL || c.Draft.DisplayFacts[0].SyncedMessageID != "om_source" || !c.Draft.DisplayFacts[0].SyncedAt.Equal(draft.DisplayFacts[0].SyncedAt) {
		t.Fatal("draft facts lost after database round trip")
	}
}

func TestAbeeDailyTwoPhaseIntegrationForwardSnapshotsPersistThroughClaim(t *testing.T) {
	_, r, job, draft := dailyTwoPhaseFixture(t)
	draft.Version = 2
	draft.PreviousStateSnapshot = json.RawMessage(`[]`)
	draft.BodySourcesComplete = true
	draft.BodySources = []AbeeDailyBodySource{
		{MessageID: "om_forward_a", ChatID: job.ChatID, Version: strings.Repeat("a", 64)},
		{MessageID: "om_forward_b", ChatID: job.ChatID, Version: strings.Repeat("a", 64)},
		{ContainerMessageID: "om_forward_a", MessageID: "om_child", ChatID: "oc_origin", Version: strings.Repeat("b", 64)},
		{ContainerMessageID: "om_forward_b", MessageID: "om_child", ChatID: "oc_origin", Version: strings.Repeat("c", 64)},
	}
	c := dailyTwoPhaseClaim(t, r, job, draft)
	if len(c.Draft.BodySources) != 4 || c.Draft.BodySources[2].ContainerMessageID != "om_forward_a" || c.Draft.BodySources[3].ContainerMessageID != "om_forward_b" || c.Draft.BodySources[2].Version == c.Draft.BodySources[3].Version {
		t.Fatal("forward snapshot identity lost in database round trip")
	}
}
