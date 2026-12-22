package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestSelfReviewAssignmentCreatesExpectedTaskPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, scenario := range []string{"Owner selects other qualified Owner", "Owner self only fails creation", "Leader self routes to PMO"} {
		t.Run(scenario, func(t *testing.T) {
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
			pd, other, pmo, business, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
			seedCreationScope(t, tx, space, business)
			for _, id := range []string{pd, other, pmo} {
				exec(`INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE')`, id, "self-review-"+id)
			}
			roleID := uuid.NewString()
			exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, roleID)
			people := []string{pd}
			pending := scenario != "Owner selects other qualified Owner"
			if !pending {
				people = append(people, other)
			}
			for _, id := range people {
				exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, id)
				exec(`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,clock_timestamp())`, uuid.NewString(), id, roleID)
				exec(`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, id, business, space)
				exec(`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, id, business)
			}
			store := NewStore(tx)
			roster, err := store.ResolveRoster(ctx, map[string][]string{"self-review-" + pd: {business}}, pmo, []string{business})
			if err != nil || roster.Leaders[business] != pd || len(roster.Owners[business]) != len(people) {
				t.Fatal("personnel resolution", roster, err)
			}
			role := Owner
			if scenario == "Leader self routes to PMO" {
				role = Leader
			}
			req, selection := uuid.NewString(), uuid.NewString()
			pmoRole := uuid.NewString()
			exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PMO','ACTIVE')`, pmoRole)
			exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type) VALUES (?,?,?,?,'PARTICIPANT')`, uuid.NewString(), req, pmo, pmoRole)
			facts, _ := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-SELF", Title: "self review boundary", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
			run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "self-review-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC), ConfigSnapshot: json.RawMessage(`{}`), Seed: 41})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := store.AcquireRunLease(ctx, run.ID, "self-review-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			// Sampling is a dependency fixture; the roster came from real resolution.
			rosterJSON, _ := json.Marshal(roster)
			exec(`UPDATE product_acceptance_runs SET state='sampled',reviewer_roster=?::jsonb WHERE id=?`, string(rosterJSON), run.ID)
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')`, req, run.ID)
			exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,?,1,?,'mandatory',?::jsonb,'{}')`, selection, run.ID, req, role, string(facts))
			at := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
			assigned, err := store.AssignSelection(ctx, selection, roster, "self-review-worker", lease.FencingToken, at)
			if scenario == "Owner self only fails creation" {
				if err == nil || !strings.Contains(err.Error(), "no_non_self_owner") || assigned.ReviewerID != "" || assigned.PendingPMO {
					t.Fatal("self-only Owner must not fall back to PMO", assigned, err)
				}
				return
			}
			want := other
			state := "assigned"
			if pending {
				want = pmo
				state = "pending_pmo"
			}
			if err != nil || assigned.ReviewerID != want || assigned.PendingPMO != pending {
				t.Fatal("self exclusion", assigned, err)
			}
			var events []Event
			writer := func(bound *gorm.DB, event Event) error {
				events = append(events, event)
				return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			}
			input := CreateReviewInput{RunOwner: "self-review-worker", FencingToken: lease.FencingToken, SelectionID: selection, RequirementURL: "https://codrive.test/board/" + req, CreatedAt: at}
			mission, err := store.CreateReview(ctx, input, writer)
			if err != nil {
				t.Fatal(err)
			}
			var record struct{ ReviewerID, ExecutionPDID, AssignmentState, Role string }
			if err := tx.Table("mission_acceptance_records").Where("mission_id=?", mission.ID).Take(&record).Error; err != nil || record.ReviewerID != want || record.ExecutionPDID != pd || record.AssignmentState != state || record.Role != string(role) {
				t.Fatal("wrong published review", record, err)
			}
			var member string
			if err := tx.Table("mission_members").Select("user_id").Where("mission_id=? AND member_type='OWNER' AND deleted_at IS NULL", mission.ID).Row().Scan(&member); err != nil || member != want {
				t.Fatal("wrong actual task assignee", member, err)
			}
			if len(events) != 1 || events[0].Type != "product_acceptance.task_created" {
				t.Fatal("creation intent", events)
			}
			again, err := store.CreateReview(ctx, input, writer)
			if err != nil || again.ID != mission.ID || len(events) != 1 {
				t.Fatal("creation replay", again, err)
			}
			_, err = store.SaveResult(ctx, ResultInput{MissionID: mission.ID, ActorID: pd, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "self-result"}, writer)
			if !errors.Is(err, ErrForbidden) {
				t.Fatal("execution PD result", err)
			}
			if pending {
				_, err = store.SaveResult(ctx, ResultInput{MissionID: mission.ID, ActorID: pmo, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "placeholder-result"}, writer)
				if !errors.Is(err, ErrInvalidState) {
					t.Fatal("placeholder result", err)
				}
				_, err = store.ApplyAction(ctx, ActionInput{MissionID: mission.ID, ActorID: pmo, Action: Complete, ExpectedResultVersion: 0, IdempotencyKey: "placeholder-complete", ConfirmMissingResult: true}, writer)
				if !errors.Is(err, ErrInvalidState) {
					t.Fatal("placeholder completion", err)
				}
			}
			if len(events) != 1 {
				t.Fatal("rejected actions emitted events", events)
			}
		})
	}
}
