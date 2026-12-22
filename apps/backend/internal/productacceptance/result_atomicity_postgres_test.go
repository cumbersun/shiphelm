package productacceptance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestResultWriteFailuresRollbackEveryProjectionPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, step := range []string{"projection", "history", "event", "receipt"} {
		t.Run(step, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			tx := db.WithContext(ctx).Begin()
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
			mission, req, sel, reviewer, pd := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO missions(id,status,task_type) VALUES (?,'pending','acceptance')`, mission)
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
			exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?)`, sel, req, reviewer, mission)
			exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, mission, sel, req, reviewer, pd)
			snapshot := func() string {
				t.Helper()
				var body string
				err := tx.Raw(`SELECT jsonb_build_object(
                    'mission',(SELECT to_jsonb(m) FROM missions m WHERE id=?),
                    'record',(SELECT to_jsonb(r) FROM mission_acceptance_records r WHERE mission_id=?),
                    'history',(SELECT coalesce(jsonb_agg(to_jsonb(h) ORDER BY result_version),'[]') FROM product_acceptance_action_receipts h WHERE receipt_scope='result_history' AND mission_id=?),
                    'receipts',(SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY idempotency_key),'[]') FROM product_acceptance_action_receipts a WHERE receipt_scope='mission' AND mission_id=?),
                    'events',(SELECT coalesce(jsonb_agg(id ORDER BY id),'[]') FROM acceptance_test_events))::text`, mission, mission, mission, mission).Row().Scan(&body)
				if err != nil {
					t.Fatal(err)
				}
				return body
			}
			before := snapshot()
			if step != "event" {
				// Inject only a persistence dependency failure; business logic
				// and all transaction writes remain the actual implementation.
				exec(`CREATE FUNCTION pg_temp.reject_acceptance_result_step() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected result persistence failure'; END $$`)
				target := map[string]string{"projection": "mission_acceptance_records", "history": "product_acceptance_action_receipts", "receipt": "product_acceptance_action_receipts"}[step]
				operation := "INSERT"
				if step == "projection" {
					operation = "UPDATE"
				}
				condition := ""
				if step == "history" {
					condition = " WHEN (NEW.receipt_scope='result_history')"
				}
				if step == "receipt" {
					condition = " WHEN (NEW.receipt_scope='mission')"
				}
				exec("CREATE TRIGGER reject_acceptance_result_step BEFORE " + operation + " ON " + target + " FOR EACH ROW" + condition + " EXECUTE FUNCTION pg_temp.reject_acceptance_result_step()")
			}
			dependencyError := errors.New("injected event persistence failure")
			calls := 0
			writer := func(bound *gorm.DB, event Event) error {
				calls++
				if err := bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error; err != nil {
					return err
				}
				if step == "event" {
					return dependencyError
				}
				return nil
			}
			store := NewStore(tx)
			input := ResultInput{MissionID: mission, ActorID: reviewer, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "atomic-result"}
			_, failure := store.SaveResult(ctx, input, writer)
			if step == "event" {
				if !errors.Is(failure, dependencyError) {
					t.Fatal("wrong event failure", failure)
				}
			} else if failure == nil || !strings.Contains(failure.Error(), "injected result persistence failure") {
				t.Fatal("did not reach injected SQL failure", failure)
			}
			if after := snapshot(); after != before {
				t.Fatal("partial result/history/receipt/event escaped rollback", before, after)
			}
			expectedCalls := 0
			if step == "event" {
				expectedCalls = 1
			}
			if step == "receipt" {
				// The completion receipt now precedes its event in the same transaction.
				expectedCalls = 1
			}
			if calls != expectedCalls {
				t.Fatal("did not reach intended failure boundary", calls, expectedCalls)
			}
			if step != "event" {
				target := map[string]string{"projection": "mission_acceptance_records", "history": "product_acceptance_action_receipts", "receipt": "product_acceptance_action_receipts"}[step]
				exec("DROP TRIGGER reject_acceptance_result_step ON " + target)
			}
			successWriter := func(bound *gorm.DB, event Event) error {
				return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			}
			out, err := store.SaveResult(ctx, input, successWriter)
			if err != nil || !out.Changed || out.ResultVersion != 1 {
				t.Fatal("same request could not recover", out, err)
			}
			committed := snapshot()
			repeated, err := store.SaveResult(ctx, input, successWriter)
			if err != nil || repeated != out || snapshot() != committed {
				t.Fatal("recovery replay changed persisted state", repeated, err)
			}
			var state struct {
				Status        string
				Result        *Result
				ResultVersion int64
			}
			if err := tx.Raw(`SELECT m.status,r.result,r.result_version FROM missions m JOIN mission_acceptance_records r ON r.mission_id=m.id WHERE m.id=?`, mission).Scan(&state).Error; err != nil || state.Status != "completed" || state.Result == nil || *state.Result != Passed || state.ResultVersion != 1 {
				t.Fatal("result did not auto-complete task", state, err)
			}
		})
	}
}
