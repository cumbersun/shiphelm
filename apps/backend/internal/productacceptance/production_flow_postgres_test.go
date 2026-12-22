package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// All stages use ONE marked disposable database with the production scoped journal.
// Shared application databases are deliberately refused; senders are fakes.
func productionPlatformDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_PRODUCTION_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated production-schema fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_production_") {
		t.Fatal("isolated production fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	compactExec(t, tx, reviewRuntimeBaseSQL(t))
	return tx
}

func productionBaseDB(t *testing.T, upgraded bool) *gorm.DB {
	t.Helper()
	tx := productionPlatformDB(t)
	if upgraded {
		compactExec(t, tx, compactSQL(t, "testdata/legacy_fourteen_tables.sql"))
		for _, name := range []string{"20261105_product_acceptance_nine_tables.sql", "20261105_product_acceptance_eight_tables.sql", "20261105_product_acceptance_seven_tables.sql"} {
			compactExec(t, tx, compactSQL(t, "../../sql/migrations/"+name))
		}
	} else {
		compactExec(t, tx, compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_schema.sql"))
	}
	return tx
}

func productionFlowDB(t *testing.T) *gorm.DB {
	t.Helper()
	tx := productionBaseDB(t, false)
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261118_acceptance_review_exemption.sql"))
	return tx
}

func TestProductionReviewFlowPostgres(t *testing.T) {
	t.Run("fresh-seven-tables", func(t *testing.T) { testProductionReviewFlow(t, false) })
	t.Run("upgraded-seven-tables", func(t *testing.T) { testProductionReviewFlow(t, true) })
}

func testProductionReviewFlow(t *testing.T, upgraded bool) {
	tx := productionBaseDB(t, upgraded)
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261118_acceptance_review_exemption.sql"))
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261120_product_acceptance_run_occurrence.sql"))
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	role := uuid.NewString()
	exec("INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')", role)
	store := NewStore(tx)
	cutoff := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return cutoff.Add(time.Minute) }
	req, _ := seedManagementCandidate(t, tx, store)
	exec("UPDATE requirements SET info_review_complexity='L4' WHERE id=?", req)
	facts, err := store.RefreshRequirement(ctx, req, store.now(), SourceOptions{})
	if err != nil || facts == nil {
		t.Fatal(facts, err)
	}
	owner, leader, manager := uuid.NewString(), uuid.NewString(), uuid.NewString()
	leaderKey, operatorKey := "leader-"+leader, "operator-"+manager
	for _, u := range []struct{ id, key string }{{owner, "owner-" + owner}, {leader, leaderKey}, {manager, operatorKey}} {
		exec("INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE')", u.id, u.key)
	}
	exec("INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')", owner)
	exec("INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())", uuid.NewString(), owner, role)
	exec("INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)", owner, facts.BusinessID, facts.SpaceID)
	exec("INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)", owner, facts.BusinessID)
	config, _ := json.Marshal(map[string]any{"WeeklyPool": true, "SpaceIDs": []string{facts.SpaceID}, "Schedule": "17:00", "LeaderBusinesses": map[string][]string{leaderKey: {facts.BusinessID}}})
	worker := "legacy-worker"
	run, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + "legacy-" + uuid.NewString(), InitialWeekStart: "2026-11-16", ScheduledAt: cutoff, ConfigSnapshot: config, Seed: 31}, worker, time.Minute, nil)
	if err != nil {
		t.Fatal("freeze and roster", err)
	}
	var roster ReviewerRoster
	if err := json.Unmarshal(run.ReviewerRoster, &roster); err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, worker, run.FencingToken); err != nil {
		t.Fatal("sample", err)
	}
	var selections []SelectionRecord
	if err := tx.Where("run_id=? AND mode<>'not_selected'", run.ID).Order("CASE WHEN role='owner' THEN 0 ELSE 1 END").Find(&selections).Error; err != nil || len(selections) != 2 {
		t.Fatal("both roles must be sampled", len(selections), err)
	}
	actor := ManagementActor{UserID: manager, CanManage: true}
	for _, selected := range selections {
		if _, err := store.AssignSelection(ctx, selected.ID, roster, worker, run.FencingToken, store.now()); err != nil {
			t.Fatal("assign actual reviewer", err)
		}
		if selected.Role == Leader {
			in := OverrideAssignmentInput{SelectionID: selected.ID, ReviewerID: manager, Reason: "explicit override", IdempotencyKey: uuid.NewString(), ExpectedVersion: 0}
			first, err := store.OverrideSelectionAssignment(ctx, actor, in)
			if err != nil {
				t.Fatal("override", err)
			}
			again, err := store.OverrideSelectionAssignment(ctx, actor, in)
			if err != nil || first != again {
				t.Fatal("override replay", err)
			}
		}
	}
	events := 0
	writer := func(db *gorm.DB, e Event) error {
		events++
		return db.Exec("INSERT INTO acceptance_test_events(id) VALUES (?)", e.ID).Error
	}
	notified := 0
	store = store.WithTaskCreated(func(*model.Mission, []model.MissionMember) { notified++ })
	var ownerMission string
	for _, selected := range selections {
		in := CreateReviewInput{SelectionID: selected.ID, RunOwner: worker, FencingToken: run.FencingToken, RequirementURL: "https://example.test/board/" + req, CreatedAt: cutoff}
		mission, err := store.CreateReview(ctx, in, writer)
		if err != nil {
			t.Fatal("create", err)
		}
		replay, err := store.CreateReview(ctx, in, writer)
		if err != nil || replay.ID != mission.ID {
			t.Fatal("create replay", err)
		}
		if selected.Role == Owner {
			ownerMission = mission.ID
		}
	}
	if notified != 2 || events != 2 {
		t.Fatalf("duplicate creation notification or event: notified=%d events=%d", notified, events)
	}
	// Legacy pending task notifications are drained using a fake provider.
	if err := store.enqueueNotification(ctx, uuid.NewString(), "task", map[string]any{"mission_id": ownerMission, "recipient_id": owner, "event_key": "legacy-created", "payload": json.RawMessage(`{}`)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	sends := 0
	var firstDelivery Delivery
	sender := testDeliverySender(func(_ context.Context, d Delivery) (string, error) {
		sends++
		if sends == 1 {
			firstDelivery = d
			return "", errors.New("fake provider failure")
		}
		if d.ID != firstDelivery.ID {
			t.Fatal("retry changed provider identity")
		}
		return "fake-task-message", nil
	})
	if handled, err := store.ProcessDelivery(ctx, worker, sender); err == nil || !handled || sends != 1 {
		t.Fatal("task failure", handled, sends, err)
	}
	if handled, err := store.ProcessDelivery(ctx, worker, sender); err != nil || handled || sends != 1 {
		t.Fatal("task backoff", handled, sends, err)
	}
	exec("UPDATE product_acceptance_action_receipts SET response=jsonb_set(response,'{next_attempt_at}',to_jsonb(now()-interval '1 second')) WHERE id=?", firstDelivery.ID)
	if handled, err := store.ProcessDelivery(ctx, worker, sender); err != nil || !handled || sends != 2 {
		t.Fatal("task retry", handled, sends, err)
	}
	if err := store.FinishDelivery(ctx, firstDelivery, "sent", "stale-message", ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("stale delivery acknowledgment", err)
	}
	// Saving and correction use the same database and scoped history journal.
	in := ResultInput{MissionID: ownerMission, ActorID: owner, Result: NotRequired, Explanation: "无需复验", ExpectedVersion: 0, IdempotencyKey: uuid.NewString()}
	failedWrite := errors.New("fake result event failure")
	if _, err := store.SaveResult(ctx, in, func(*gorm.DB, Event) error { return failedWrite }); !errors.Is(err, failedWrite) {
		t.Fatal("result rollback", err)
	}
	var unchanged Record
	if err := tx.Where("mission_id=?", ownerMission).Take(&unchanged).Error; err != nil || unchanged.Result != nil || unchanged.ResultVersion != 0 {
		t.Fatal("result rollback leaked", unchanged, err)
	}
	saved, err := store.SaveResult(ctx, in, writer)
	if err != nil || saved.Status != "completed" {
		t.Fatal("save", saved, err)
	}
	replay, err := store.SaveResult(ctx, in, writer)
	if err != nil || replay != saved {
		t.Fatal("save replay", err)
	}
	in.ExpectedVersion = 1
	in.IdempotencyKey = uuid.NewString()
	in.Explanation = "更正说明"
	if _, err := store.SaveResult(ctx, in, writer); err != nil {
		t.Fatal("correct explanation", err)
	}
	var notes []string
	if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='result_history' AND mission_id=?", ownerMission).Order("result_version").Pluck("explanation", &notes).Error; err != nil || len(notes) != 2 || notes[1] != "更正说明" {
		t.Fatal("history", notes, err)
	}
	// A fresh requirement exercises manual creation, rollback and replay.
	manual, _ := seedManagementCandidate(t, tx, store)
	mi := ManualReviewInput{RequirementID: manual, Role: Owner, ReviewerID: owner, Reason: "manual check", IdempotencyKey: uuid.NewString()}
	fail := errors.New("fake outbox failure")
	if _, err := store.CreateManualReview(ctx, actor, mi, SourceOptions{}, "https://example.test", func(*gorm.DB, Event) error { return fail }); !errors.Is(err, fail) {
		t.Fatal("manual rollback", err)
	}
	if notified != 2 {
		t.Fatal("rollback sent notification")
	}
	first, err := store.CreateManualReview(ctx, actor, mi, SourceOptions{}, "https://example.test", writer)
	if err != nil {
		t.Fatal("manual create", err)
	}
	again, err := store.CreateManualReview(ctx, actor, mi, SourceOptions{}, "https://example.test", writer)
	if err != nil || first != again || notified != 3 {
		t.Fatal("manual replay", err, notified)
	}
	store.now = time.Now
	// Operational alert aggregation and delivery stay in scoped notification journal.
	scope := AlertScope{Environment: "legacy-alert", PolicyKey: uuid.NewString(), AlertRecipientUserKey: operatorKey}
	exec(`UPDATE product_acceptance_selections SET diagnostic='{"stage":"generation","message":"fake recoverable failure"}'::jsonb WHERE id=?`, first.SelectionID)
	if refreshed, err := store.RefreshAlerts(ctx, scope); err != nil || refreshed.Queued != 1 {
		t.Fatal("alert aggregation", refreshed, err)
	}
	if refreshed, err := store.RefreshAlerts(ctx, scope); err != nil || refreshed.Queued != 0 {
		t.Fatal("alert dedupe", refreshed, err)
	}
	exec(`UPDATE product_acceptance_selections SET diagnostic='{"stage":"generation","message":"updated private diagnostic"}'::jsonb WHERE id=?`, first.SelectionID)
	if refreshed, err := store.RefreshAlerts(ctx, scope); err != nil || refreshed.Queued != 0 {
		t.Fatal("private alert update", refreshed, err)
	}
	var digest string
	if err := tx.Raw("SELECT (response->'payload')::text FROM product_acceptance_action_receipts WHERE receipt_scope='notification' AND response->>'kind'='alert_state' AND response->>'environment'=? AND response->>'policy_key'=? AND response->>'recipient_id'=?", scope.Environment, scope.PolicyKey, manager).Scan(&digest).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(digest, "updated private diagnostic") {
		t.Fatal("private digest not updated", digest)
	}
	alerts := 0
	if handled, err := store.ProcessAlertDelivery(ctx, worker, func() (AlertScope, error) { return scope, nil }, testAlertSender(func(context.Context, AlertNotice) (string, error) { alerts++; return "fake-alert-message", nil })); err != nil || !handled || alerts != 1 {
		t.Fatal("alert delivery", handled, alerts, err)
	}
	transfer := ActionInput{MissionID: first.MissionID, ActorID: manager, CanManage: true, Action: AssignReviewer, NewReviewerID: leader, Reason: "handoff", ExpectedResultVersion: 0, IdempotencyKey: uuid.NewString()}
	if _, err := store.ApplyAction(ctx, transfer, writer); err != nil {
		t.Fatal("task transfer", err)
	}
	forbidden := ResultInput{MissionID: first.MissionID, ActorID: owner, Result: Passed, ExpectedVersion: 0, IdempotencyKey: uuid.NewString()}
	if _, err := store.SaveResult(ctx, forbidden, writer); !errors.Is(err, ErrForbidden) {
		t.Fatal("former reviewer retained write access", err)
	}
	if _, err := store.ApplyAction(ctx, ActionInput{MissionID: first.MissionID, ActorID: leader, Action: Start, ExpectedResultVersion: 0, IdempotencyKey: uuid.NewString()}, writer); err != nil {
		t.Fatal("start", err)
	}
	if _, err := store.SaveResult(ctx, ResultInput{MissionID: first.MissionID, ActorID: leader, Result: ConditionalPassed, ExpectedVersion: 0, IdempotencyKey: uuid.NewString()}, writer); err != nil {
		t.Fatal("transferred task save", err)
	}
	if _, err := store.ApplyAction(ctx, ActionInput{MissionID: first.MissionID, ActorID: manager, CanManage: true, Action: Reopen, Reason: "recheck", ExpectedResultVersion: 1, IdempotencyKey: uuid.NewString()}, writer); err != nil {
		t.Fatal("reopen", err)
	}
	if _, err := store.SaveResult(ctx, ResultInput{MissionID: first.MissionID, ActorID: leader, Result: NotRequired, Explanation: "复核后无需复验", ExpectedVersion: 1, IdempotencyKey: uuid.NewString()}, writer); err != nil {
		t.Fatal("reopened task save", err)
	}
	if refreshed, err := store.RefreshAlerts(ctx, scope); err != nil || refreshed.Queued != 1 {
		t.Fatal("resolved alert", refreshed, err)
	}
	if handled, err := store.ProcessAlertDelivery(ctx, worker, func() (AlertScope, error) { return scope, nil }, testAlertSender(func(_ context.Context, n AlertNotice) (string, error) {
		if !n.HasResolved {
			t.Fatal("missing recovery notice")
		}
		return "fake-recovery-message", nil
	})); err != nil || !handled {
		t.Fatal("recovery delivery", handled, err)
	}
	if err := deleteTestBenchRun(tx, manager, run.ID); err != nil {
		t.Fatal("clear generated batch", err)
	}
	var remaining int64
	if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='result_history' AND mission_id=?", ownerMission).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatal("batch clear left result history")
	}
	if err := tx.Table("missions").Where("id=? AND deleted_at IS NULL", first.MissionID).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatal("batch clear removed unrelated manual task")
	}
	if _, err := store.Diagnostics(ctx, actor, DiagnosticsQuery{PageSize: 20}); err != nil {
		t.Fatal("diagnostics", err)
	}
}
