package productacceptance

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestMissingResultCompletionSerializesWithResultAndTransferPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, scenario := range []string{"result before completion", "completion before result", "transfer before completion", "completion before transfer"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			mission, req, sel, reviewer, pd, pmo, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec := func(q string, args ...any) {
				t.Helper()
				if err := db.WithContext(ctx).Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE'),(?,'ACTIVE')`, reviewer, pmo, other)
			exec(`INSERT INTO missions(id,status,task_type) VALUES (?,'pending','acceptance')`, mission)
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
			exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?)`, sel, req, reviewer, mission)
			exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, mission, sel, req, reviewer, pd)
			exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES (?,?,?,'OWNER')`, uuid.NewString(), mission, reviewer)
			var beforeEvents int64
			if err := db.Table("acceptance_test_events").Count(&beforeEvents).Error; err != nil {
				t.Fatal(err)
			}
			wantEventType := "product_acceptance.result_confirmed"
			writer := func(tx *gorm.DB, event Event) error {
				if event.Type != wantEventType && !((scenario == "result before completion" || scenario == "completion before result") && event.Type == "product_acceptance.task_completed") {
					return fmt.Errorf("unexpected event type: %s", event.Type)
				}
				return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			}
			result := func(s *Store) error {
				_, err := s.SaveResult(ctx, ResultInput{MissionID: mission, ActorID: reviewer, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "result"}, writer)
				return err
			}
			complete := func(s *Store) error {
				_, err := s.ApplyAction(ctx, ActionInput{MissionID: mission, ActorID: reviewer, Action: Complete, ExpectedResultVersion: 0, IdempotencyKey: "complete", ConfirmMissingResult: true}, writer)
				return err
			}
			transfer := func(s *Store) error {
				_, err := s.ApplyAction(ctx, ActionInput{MissionID: mission, ActorID: pmo, CanManage: true, Action: AssignReviewer, NewReviewerID: other, Reason: "concurrent reassignment", ExpectedResultVersion: 0, IdempotencyKey: "transfer"}, writer)
				return err
			}
			first, second := result, complete
			wantError := ErrConflict
			wantStatus, wantReviewer := "completed", reviewer
			wantResultVersion := int64(1)
			wantHistory, wantEvents, wantReceipts := int64(1), int64(2), int64(2)
			var wantFirstError error
			if scenario != "result before completion" {
				wantEvents, wantReceipts = 1, 1
			}
			switch scenario {
			case "completion before result":
				first, second = complete, result
				wantFirstError = ErrInvalidState
				wantError = nil
				wantEvents, wantReceipts = 2, 2
				wantEventType = "product_acceptance.result_confirmed"
			case "transfer before completion":
				wantStatus = "pending"
				first, second = transfer, complete
				wantEventType = "product_acceptance.mission_changed"
				wantError = ErrForbidden
				wantReviewer = other
				wantResultVersion = 0
				wantHistory = 0
			case "completion before transfer":
				first, second = complete, transfer
				wantFirstError = ErrInvalidState
				wantError = nil
				wantStatus = "pending"
				wantResultVersion = 0
				wantHistory = 0
				wantReviewer = other
				wantEventType = "product_acceptance.mission_changed"
			}
			held := db.WithContext(ctx).Begin()
			if held.Error != nil {
				t.Fatal(held.Error)
			}
			defer held.Rollback()
			// Keep the outer lock even if the first action is rejected and its
			// nested transaction rolls back to a savepoint.
			if err := held.Exec(`SELECT id FROM missions WHERE id=? FOR UPDATE`, mission).Error; err != nil {
				t.Fatal(err)
			}
			if err := first(NewStore(held)); !errors.Is(err, wantFirstError) {
				t.Fatal("first operation", err)
			}
			var holder int
			if err := held.Raw(`SELECT pg_backend_pid()`).Scan(&holder).Error; err != nil {
				t.Fatal(err)
			}
			loser := make(chan error, 1)
			go func() { loser <- second(NewStore(db)) }()
			poll := time.NewTicker(5 * time.Millisecond)
			defer poll.Stop()
			for {
				var waiting bool
				if err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND ?=ANY(pg_blocking_pids(pid)))`, holder).Scan(&waiting).Error; err != nil {
					t.Fatal(err)
				}
				if waiting {
					break
				}
				select {
				case err := <-loser:
					t.Fatal("second operation bypassed held transaction", err)
				case <-ctx.Done():
					t.Fatal("no actual database wait", ctx.Err())
				case <-poll.C:
				}
			}
			if err := held.Commit().Error; err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-loser:
				if !errors.Is(err, wantError) {
					t.Fatal("wrong stale operation error", err, wantError)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			var state struct {
				Status, ReviewerID string
				ResultVersion      int64
				Result             *Result
			}
			if err := db.Raw(`SELECT m.status,r.reviewer_id,r.result,r.result_version FROM missions m JOIN mission_acceptance_records r ON r.mission_id=m.id WHERE m.id=?`, mission).Scan(&state).Error; err != nil {
				t.Fatal(err)
			}
			if state.Status != wantStatus || state.ReviewerID != wantReviewer || state.ResultVersion != wantResultVersion || (state.Result == nil) != (wantResultVersion == 0) {
				t.Fatal("wrong winner state", state)
			}
			if state.Result != nil && *state.Result != Passed {
				t.Fatal("wrong saved result", state)
			}
			var history, receipts, afterEvents int64
			for _, q := range []struct {
				table string
				out   *int64
			}{{"(SELECT * FROM product_acceptance_action_receipts WHERE receipt_scope='result_history') AS history", &history}, {"(SELECT * FROM product_acceptance_action_receipts WHERE receipt_scope='mission') AS receipts", &receipts}} {
				if err := db.Table(q.table).Where("mission_id=?", mission).Count(q.out).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Table("acceptance_test_events").Count(&afterEvents).Error; err != nil {
				t.Fatal(err)
			}
			if history != wantHistory || receipts != wantReceipts || afterEvents-beforeEvents != wantEvents {
				t.Fatal("loser wrote history/receipt/event", history, receipts, afterEvents-beforeEvents)
			}
			if wantFirstError != nil {
				return // Rejected actions have no receipt to replay.
			}
			if err := first(NewStore(db)); err != nil {
				t.Fatal("winner retry", err)
			}
			var repeatedEvents int64
			if err := db.Table("acceptance_test_events").Count(&repeatedEvents).Error; err != nil || repeatedEvents != afterEvents {
				t.Fatal("winner replay duplicated event", repeatedEvents, err)
			}
		})
	}
}
