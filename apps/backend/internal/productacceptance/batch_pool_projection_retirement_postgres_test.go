package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/model"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBatchPoolWithoutQualificationTablesPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RELEASE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable empty PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_release_") {
		t.Fatal("disposable release database required", err)
	}
	for _, scenario := range []struct{ name, environment, policy string }{{"Friday", "production", "weekly-v1"}, {"one-click", "test", TestBenchPolicyPrefix + "batch-only"}} {
		t.Run(scenario.name, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(q string, args ...any) {
				t.Helper()
				if err := tx.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(reviewRuntimeBaseSQL(t))
			migration, err := os.ReadFile("../../sql/releases/REQ-5263-preproduction/01_schema.sql")
			if err != nil {
				t.Fatal(err)
			}
			exec(regexp.MustCompile(`(?m)^(BEGIN;|COMMIT;)\s*$`).ReplaceAllString(string(migration), ""))
			// A missing retired table must not be tolerated as an empty query result.
			exec(`DROP TABLE IF EXISTS product_acceptance_candidates,product_acceptance_candidate_revisions,product_acceptance_policies,product_acceptance_schedule_configuration,product_acceptance_schedule_observations,product_acceptance_missed_schedules CASCADE`)
			ctx := context.Background()
			notified := []string{}
			store := NewStore(tx).WithTaskCreated(func(m *model.Mission, _ []model.MissionMember) { notified = append(notified, m.ID) })
			cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return cutoff }
			pdRole, pmoRole, pmo := uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE'),(?,'PMO','ACTIVE')`, pdRole, pmoRole)
			exec(`INSERT INTO users(id,status,user_key,username) VALUES (?,'ACTIVE','batch-pmo','PMO')`, pmo)
			good, _ := seedManagementCandidate(t, tx, store)
			invalid, invalidPD := seedManagementCandidate(t, tx, store)
			claimed, _ := seedManagementCandidate(t, tx, store)
			randomA, _ := seedManagementCandidate(t, tx, store)
			randomB, _ := seedManagementCandidate(t, tx, store)
			exec(`UPDATE requirements SET info_review_complexity='L2' WHERE id IN (?,?)`, randomA, randomB)
			exec(`UPDATE requirements SET lead_business_id=(SELECT lead_business_id FROM requirements WHERE id=?),project_id=(SELECT project_id FROM requirements WHERE id=?) WHERE id=?`, randomA, randomA, randomB)
			for _, id := range []string{randomA, randomB} {
				exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type,is_primary) VALUES (?,?,?,?,'OWNER',false)`, uuid.NewString(), id, pmo, pmoRole)
			}
			exec(`UPDATE requirements SET info_review_complexity='L4' WHERE id=?`, good)
			exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, invalidPD)
			exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type,is_primary) VALUES (?,?,?,?,'OWNER',false)`, uuid.NewString(), good, pmo, pmoRole)
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, claimed)
			seedQualifiedReviewOwnerForRequirement(t, tx, good)
			seedQualifiedReviewOwnerForRequirement(t, tx, randomA)
			var allowedSpaces []string
			if err := tx.Table("projects").Pluck("space_id", &allowedSpaces).Error; err != nil {
				t.Fatal(err)
			}
			// Recovery assertions below require both roles to exist. Configure a
			// real Leader rather than relying on the removed missing-map fallback.
			var leaderBusinesses []string
			if err := tx.Table("business").Pluck("id", &leaderBusinesses).Error; err != nil {
				t.Fatal(err)
			}
			rawSnapshot, err := json.Marshal(map[string]any{"WeeklyPool": true, "Schedule": "17:00", "SpaceIDs": allowedSpaces, "LeaderBusinesses": map[string][]string{"batch-pmo": leaderBusinesses}})
			if err != nil {
				t.Fatal(err)
			}
			snapshot := json.RawMessage(rawSnapshot)
			outside, _ := seedManagementCandidate(t, tx, store)
			var outsideSpace string
			if err := tx.Raw(`SELECT p.space_id::text FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?`, outside).Scan(&outsideSpace).Error; err != nil {
				t.Fatal(err)
			}

			// A failed pool write rolls back the run and reservations atomically.
			exec(`CREATE FUNCTION batch_pool_reject_probe() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'batch pool write unavailable'; END $$;
            CREATE TRIGGER batch_pool_reject_probe BEFORE INSERT ON product_acceptance_run_candidates FOR EACH ROW EXECUTE FUNCTION batch_pool_reject_probe();`)
			if _, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: scenario.environment, PolicyKey: scenario.policy, InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: snapshot, Seed: 31}, "batch-test", time.Minute, nil); err == nil {
				t.Fatal("pool write error ignored")
			}
			var leaked int64
			if err := tx.Table("product_acceptance_runs").Where("environment=? AND policy_key=?", scenario.environment, scenario.policy).Count(&leaked).Error; err != nil || leaked != 0 {
				t.Fatal("failed freeze retained a run", leaked, err)
			}
			if err := tx.Table("product_acceptance_claims").Where("source='automatic'").Count(&leaked).Error; err != nil || leaked != 0 {
				t.Fatal("failed freeze consumed participation", leaked, err)
			}
			exec(`DROP TRIGGER batch_pool_reject_probe ON product_acceptance_run_candidates;DROP FUNCTION batch_pool_reject_probe()`)

			run, created, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: scenario.environment, PolicyKey: scenario.policy, InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: snapshot, Seed: 31}, "batch-test", time.Minute, nil)
			if err != nil || !created {
				t.Fatal("establish", created, err)
			}
			var frozen []RunCandidate
			if err := tx.Where("run_id=?", run.ID).Find(&frozen).Error; err != nil {
				t.Fatal(err)
			}
			if len(frozen) != 4 {
				t.Fatalf("want three eligible and one invalid judgments, got %d", len(frozen))
			}
			var outsideCount int64
			if err := tx.Model(&RunCandidate{}).Where("run_id=? AND requirement_id=?", run.ID, outside).Count(&outsideCount).Error; err != nil || outsideCount != 0 {
				t.Fatal("outside space entered batch", outsideCount, err)
			}
			if err := tx.Table("product_acceptance_claims").Where("requirement_id=?", outside).Count(&outsideCount).Error; err != nil || outsideCount != 0 {
				t.Fatal("outside space consumed history", outsideCount, err)
			}
			states := map[string]string{}
			for _, row := range frozen {
				var f CandidateFacts
				if err := json.Unmarshal(row.Facts, &f); err != nil {
					t.Fatal(err)
				}
				states[row.RequirementID] = f.State
			}
			if states[good] != "eligible" || states[invalid] != "quarantined" || states[claimed] != "" {
				t.Fatal("wrong judgments", states)
			}
			if _, err := store.Diagnostics(ctx, ManagementActor{UserID: pmo, CanManage: true}, DiagnosticsQuery{}); err != nil {
				t.Fatal("diagnostics depend on retired tables", err)
			}
			if _, err := store.activeAlertIssues(ctx, AlertScope{Environment: scenario.environment, PolicyKey: scenario.policy}); err != nil {
				t.Fatal("alerts depend on retired tables", err)
			}
			if scenario.environment == "test" {
				page, err := store.TestBenchPage(ctx, ManagementActor{UserID: pmo, CanManage: true}, "test", "candidates", run.ID, "", "")
				if err != nil || len(page.Entries) != 4 {
					t.Fatal("batch-scoped pool", page, err)
				}
			}
			tx.SavePoint("frozen_hash_probe")
			exec(`UPDATE product_acceptance_run_candidates SET facts=jsonb_set(facts,'{grade}','2') WHERE run_id=? AND requirement_id=?`, run.ID, good)
			if err := store.SampleRun(ctx, run.ID, "batch-test", run.FencingToken); !errors.Is(err, ErrStaleCandidate) {
				t.Fatal("frozen evidence corruption ignored", err)
			}
			if err := tx.RollbackTo("frozen_hash_probe").Error; err != nil {
				t.Fatal(err)
			}

			// Changes after freeze must neither requalify nor reroll the original pool.
			exec(`UPDATE work_items SET status='pending' WHERE requirement_id=?`, good)
			exec(`UPDATE requirements SET title='renamed after freeze' WHERE id=?`, good)
			// The draw-only console action stops at the existing SampleRun boundary.
			// Sampling must persist decisions/claims without any public creation.
			if err := store.SampleRun(ctx, run.ID, "batch-test", run.FencingToken); err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"missions", "mission_acceptance_records", "acceptance_test_events", "activity_outbox"} {
				var n int64
				if err := tx.Table(table).Count(&n).Error; err != nil || n != 0 {
					t.Fatal("draw-only caused creation side effects", table, n, err)
				}
			}
			var sampled Run
			if err := tx.Where("id=?", run.ID).Take(&sampled).Error; err != nil || sampled.State != "sampled" {
				t.Fatal("draw did not stop at sampled", sampled.State, err)
			}
			if scenario.environment == "test" {
				page, err := store.TestBenchPage(ctx, ManagementActor{UserID: pmo, CanManage: true}, "test", "selections", run.ID, "", "")
				if err != nil || len(page.Entries) != 6 {
					t.Fatal("draw decisions unavailable", len(page.Entries), err)
				}
				for _, decision := range page.Entries {
					if decision.MissionID != "" {
						t.Fatal("draw decision unexpectedly has a task", decision)
					}
				}
				// Production recovery uses exact policy identity, never the console prefix.
				background, err := store.RecoverableRunPage(ctx, "test", "weekly-v1", nil, 20)
				if err != nil || len(background) != 0 {
					t.Fatal("background can continue console draw", background, err)
				}
			}
			attempts := 0
			broken := errors.New("event publication unavailable")
			enqueue := func(tx *gorm.DB, e Event) error {
				attempts++
				if attempts == 2 {
					return broken
				}
				return tx.Exec(`INSERT INTO acceptance_test_events VALUES (?)`, e.ID).Error
			}
			first, err := store.ResumeRun(ctx, ResumeRunInput{RunID: run.ID, Owner: "batch-test", FencingToken: run.FencingToken, Now: func() time.Time { return cutoff }, RequirementURL: func(f FrozenFacts) (string, error) { return "https://codrive.test/board/" + f.RequirementID, nil }}, enqueue)
			if !errors.Is(err, broken) || first.Created != 3 || first.Failed != 1 {
				t.Fatal("partial failure", first, err)
			}
			var pending SelectionRecord
			if err := tx.Where("run_id=? AND state='error' AND mission_id IS NULL", run.ID).Take(&pending).Error; err != nil {
				t.Fatal(err)
			}
			repair := OverrideAssignmentInput{SelectionID: pending.ID, ReviewerID: pmo, Reason: "repair failed assignment", IdempotencyKey: "repair-nine-tables", ExpectedVersion: pending.OverrideVersion}
			fixed, err := store.OverrideSelectionAssignment(ctx, ManagementActor{UserID: pmo, CanManage: true}, repair)
			if err != nil || fixed.AssignmentVersion != pending.OverrideVersion+1 {
				t.Fatal("unified assignment history failed", fixed, err)
			}
			replayed, err := store.OverrideSelectionAssignment(ctx, ManagementActor{UserID: pmo, CanManage: true}, repair)
			if err != nil || replayed != fixed {
				t.Fatal("assignment retry changed response", replayed, err)
			}
			alertScope := AlertScope{Environment: scenario.environment, PolicyKey: scenario.policy, AlertRecipientUserKey: "batch-pmo"}
			alerts, err := store.RefreshAlerts(ctx, alertScope)
			if err != nil || alerts.Queued != 1 {
				t.Fatal("dedicated alert state/delivery not created", alerts, err)
			}
			alerts, err = store.RefreshAlerts(ctx, alertScope)
			if err != nil || alerts.Queued != 0 {
				t.Fatal("unchanged alert digest duplicated", alerts, err)
			}
			alertCalls := 0
			exec(`UPDATE product_acceptance_action_receipts SET response=response || jsonb_build_object('next_attempt_at',clock_timestamp()-interval '1 second') WHERE receipt_scope='notification' AND response->>'kind'='alert' AND response->>'environment'=? AND response->>'policy_key'=?`, scenario.environment, scenario.policy)
			alertSender := testAlertSender(func(_ context.Context, notice AlertNotice) (string, error) {
				alertCalls++
				if notice.RecipientID != pmo {
					t.Fatal("wrong Lark alert recipient", notice)
				}
				return "fake-lark-alert-message", nil
			})
			if handled, err := store.ProcessAlertDelivery(ctx, "alert-test", func() (AlertScope, error) { return alertScope, nil }, alertSender); err != nil || !handled || alertCalls != 1 {
				t.Fatal("dedicated alert processing failed", handled, alertCalls, err)
			}
			if handled, err := store.ProcessAlertDelivery(ctx, "alert-test", func() (AlertScope, error) { return alertScope, nil }, alertSender); err != nil || handled || alertCalls != 1 {
				t.Fatal("alert worker claimed a task notice or digest state", handled, alertCalls, err)
			}
			var before string
			if err := tx.Raw(`SELECT jsonb_agg(jsonb_build_array(id,role,mode,reviewer_id,frozen_facts) ORDER BY id)::text FROM product_acceptance_selections WHERE run_id=?`, run.ID).Scan(&before).Error; err != nil {
				t.Fatal(err)
			}
			changedScope, _ := json.Marshal(map[string]any{"WeeklyPool": true, "Schedule": "17:00", "SpaceIDs": []string{outsideSpace}})
			again, created, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: scenario.environment, PolicyKey: scenario.policy, InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: changedScope, Seed: 99}, "batch-test", time.Minute, nil)
			if err != nil || created || again.ID != run.ID || string(again.ConfigSnapshot) != string(run.ConfigSnapshot) {
				t.Fatal("recreated batch", again, created, err)
			}
			resume := ResumeRunInput{RunID: run.ID, Owner: "batch-test", FencingToken: run.FencingToken, Now: func() time.Time { return cutoff }, RequirementURL: func(f FrozenFacts) (string, error) { return "https://codrive.test/board/" + f.RequirementID, nil }}
			for i := 0; i < 2; i++ {
				result, err := store.ResumeRun(ctx, resume, enqueue)
				if err != nil || result.State != "completed" {
					t.Fatal("retry", result, err)
				}
			}
			var after string
			if err := tx.Raw(`SELECT jsonb_agg(jsonb_build_array(id,role,mode,reviewer_id,frozen_facts) ORDER BY id)::text FROM product_acceptance_selections WHERE run_id=?`, run.ID).Scan(&after).Error; err != nil || after != before {
				t.Fatal("retry changed choices", err)
			}
			for _, table := range []string{"missions", "mission_acceptance_records", "acceptance_test_events"} {
				var n int64
				if err := tx.Table(table).Count(&n).Error; err != nil || n != 4 {
					t.Fatal("duplicate or missing output", table, n, err)
				}
			}
			if len(notified) != 4 {
				t.Fatal("ordinary task notification replayed or missed", notified)
			}
			var claimedCount int64
			if err := tx.Table("product_acceptance_claims").Where("requirement_id=? AND state='committed'", good).Count(&claimedCount).Error; err != nil || claimedCount != 1 {
				t.Fatal("participation lost", err)
			}
			var notSelected int64
			if err := tx.Table("product_acceptance_selections").Where("run_id=? AND mode='not_selected'", run.ID).Count(&notSelected).Error; err != nil || notSelected != 2 {
				t.Fatal("unselected decisions lost", notSelected, err)
			}
			for _, id := range []string{randomA, randomB} {
				var n int64
				if err := tx.Table("product_acceptance_claims").Where("requirement_id=? AND state='committed'", id).Count(&n).Error; err != nil || n != 1 {
					t.Fatal("unselected requirement must remain in history", n, err)
				}
			}
			own, err := store.Diagnostics(ctx, ManagementActor{UserID: invalidPD, CanManage: true}, DiagnosticsQuery{RequirementID: invalid})
			if err != nil || len(own.Entries) != 0 {
				t.Fatal("unpublished PD diagnostics visible", own, err)
			}
			manual, _ := seedManagementCandidate(t, tx, store)
			manualInput := ManualReviewInput{RequirementID: manual, Role: Leader, ReviewerID: pmo, Reason: "explicit management", IdempotencyKey: "manual-batch-only"}
			manualFirst, err := store.CreateManualReview(ctx, ManagementActor{UserID: pmo, CanManage: true}, manualInput, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+manual, enqueue)
			if err != nil || manualFirst.MissionID == "" {
				t.Fatal("manual management depends on retired tables", err)
			}
			manualAgain, err := store.CreateManualReview(ctx, ManagementActor{UserID: pmo, CanManage: true}, manualInput, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+manual, enqueue)
			if err != nil || manualAgain.MissionID != manualFirst.MissionID {
				t.Fatal("manual management replay changed", err)
			}

			// Result and status rules must work without database triggers.
			if _, err := store.ApplyAction(ctx, ActionInput{MissionID: manualFirst.MissionID, ActorID: pmo, Action: Complete, ExpectedResultVersion: 0, IdempotencyKey: "missing-result"}, enqueue); !errors.Is(err, ErrInvalidState) {
				t.Fatal("completed without result", err)
			}
			if _, err := store.SaveResult(ctx, ResultInput{MissionID: manualFirst.MissionID, ActorID: invalidPD, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "wrong-reviewer"}, enqueue); !errors.Is(err, ErrForbidden) {
				t.Fatal("result permissions bypassed", err)
			}
			version := int64(1)
			resultInput := ResultInput{MissionID: manualFirst.MissionID, ActorID: pmo, Result: Passed, ExpectedVersion: 0, ExpectedMissionVersion: &version, IdempotencyKey: "confirmed-result"}
			result, err := store.SaveResult(ctx, resultInput, enqueue)
			if err != nil || result.Status != "completed" || result.ResultVersion != 1 {
				t.Fatal("result completion failed", result, err)
			}
			repeated, err := store.SaveResult(ctx, resultInput, enqueue)
			if err != nil || repeated != result {
				t.Fatal("result retry changed outcome", repeated, err)
			}
			stale := resultInput
			stale.Result = Failed
			stale.IdempotencyKey = "stale-result"
			if _, err := store.SaveResult(ctx, stale, enqueue); !errors.Is(err, ErrConflict) {
				t.Fatal("stale result version accepted", err)
			}
			var history int64
			if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='result_history' AND mission_id=?", manualFirst.MissionID).Count(&history).Error; err != nil || history != 1 {
				t.Fatal("result history duplicated or missing", history, err)
			}

			exec(`UPDATE resource_pool_profiles SET in_sync_scope=true WHERE user_id=?`, invalidPD)
			// Repair alone no longer re-admits an old completion. A new PD
			// acceptance cycle must complete inside the next intake window.
			exec(`UPDATE work_items SET completed_at=? WHERE requirement_id=?`, cutoff.Add(time.Hour), invalid)
			exec(`UPDATE work_items SET status='completed' WHERE requirement_id=?`, good)

			if _, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: scenario.environment, PolicyKey: scenario.policy, InitialWeekStart: "2026-11-09", ScheduledAt: cutoff.Add(7 * 24 * time.Hour), ConfigSnapshot: snapshot, Seed: 42}); !errors.Is(err, ErrConflict) {
				t.Fatal("initial scope changed after first run", err)
			}

			next, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: scenario.environment, PolicyKey: scenario.policy, InitialWeekStart: "2026-11-02", ScheduledAt: cutoff.Add(7 * 24 * time.Hour), ConfigSnapshot: snapshot, Seed: 42}, "batch-next", time.Minute, nil)
			if err != nil {
				t.Fatal(err)
			}
			var n int64
			if err := tx.Model(&RunCandidate{}).Where("run_id=? AND requirement_id IN ?", next.ID, []string{good, claimed, randomA, randomB, outside}).Count(&n).Error; err != nil || n != 0 {
				t.Fatal("historical requirement reentered", n, err)
			}
			var repaired RunCandidate
			if err := tx.Where("run_id=? AND requirement_id=?", next.ID, invalid).Take(&repaired).Error; err != nil {
				t.Fatal("repaired unclaimed source was not reconsidered", err)
			}
			var repairedFacts CandidateFacts
			if err := json.Unmarshal(repaired.Facts, &repairedFacts); err != nil || repairedFacts.State != "eligible" {
				t.Fatal("repair not in new batch", repairedFacts, err)
			}
			resolved, err := store.Diagnostics(ctx, ManagementActor{UserID: pmo, CanManage: true}, DiagnosticsQuery{RequirementID: invalid})
			if err != nil || len(resolved.Entries) != 0 {
				t.Fatal("old quarantine was not superseded", resolved, err)
			}
			issues, err := store.activeAlertIssues(ctx, AlertScope{Environment: scenario.environment, PolicyKey: scenario.policy})
			if err != nil {
				t.Fatal(err)
			}
			for _, issue := range issues {
				if issue.Kind == "candidate" && issue.RequirementID == invalid {
					t.Fatal("old quarantine alert persisted after repair")
				}
			}
			if scenario.environment == "test" {
				page, err := store.TestBenchPage(ctx, ManagementActor{UserID: pmo, CanManage: true}, "test", "candidates", run.ID, "", "quarantined")
				if err != nil || len(page.Entries) != 1 || page.Entries[0].RequirementID != invalid {
					t.Fatal("new batch overwrote original pool", page, err)
				}
			}

		})
	}
}
