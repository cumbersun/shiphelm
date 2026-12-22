package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testLockedOwnerQualification(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	for _, scenario := range []string{"owner_flag_removed", "membership_removed", "membership_wrong_space", "out_of_sync", "employment_inactive", "latest_role_not_pd", "platform_inactive", "platform_deleted", "business_inactive"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			owner, replacement, pd, business, req, selection := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			space := uuid.NewString()
			runID := uuid.NewString()
			otherOwner := uuid.NewString()
			var pdRole string
			if err := tx.Raw(`SELECT id FROM roles WHERE role_key='PD' AND status='ACTIVE' LIMIT 1`).Scan(&pdRole).Error; err != nil {
				t.Fatal(err)
			}
			statements := []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO business(id) VALUES (?)`, []any{business}},
				{`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE'),(?,'ACTIVE'),(?,'ACTIVE')`, []any{owner, replacement, pd, otherOwner}},
				{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{owner}},
				{`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())`, []any{uuid.NewString(), owner, pdRole}},
				{`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, []any{owner, business, space}},
				{`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, []any{owner, business}},
				{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{otherOwner}},
				{`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())`, []any{uuid.NewString(), otherOwner, pdRole}},
				{`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, []any{otherOwner, business, space}},
				{`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, []any{otherOwner, business}},
				{`INSERT INTO product_acceptance_runs(id,environment,policy_key,week_start,scheduled_at,cutoff_at,config_snapshot,algorithm_version,random_state,state,reviewer_roster) VALUES (?,?,'weekly','2026-11-02',now(),now(),'{}','pd-grade-matching-v1','{}','generating','{}')`, []any{runID, runID}},
				{`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')`, []any{req, runID}},
			}
			for _, statement := range statements {
				if err := tx.Exec(statement.sql, statement.args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			facts, _ := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-LOCKED", Title: "locked owner", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
			if err := tx.Exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,reservation_active,assigned_at,assignment_snapshot) VALUES (?,?,?,1,'owner','random',?::jsonb,'{}',?,'assigned',true,now(),'{"frozen":true}')`, selection, runID, req, string(facts), owner).Error; err != nil {
				t.Fatal(err)
			}
			seedCreationScope(t, tx, space, business)
			switch scenario {
			case "owner_flag_removed":
				if err := tx.Exec(`DELETE FROM resource_pool_business_owners WHERE user_id=?`, owner).Error; err != nil {
					t.Fatal(err)
				}
			case "membership_removed":
				if err := tx.Exec(`DELETE FROM resource_pool_businesses WHERE user_id=?`, owner).Error; err != nil {
					t.Fatal(err)
				}
			case "membership_wrong_space":
				if err := tx.Exec(`UPDATE resource_pool_businesses SET space_id=? WHERE user_id=?`, uuid.NewString(), owner).Error; err != nil {
					t.Fatal(err)
				}
			case "out_of_sync":
				if err := tx.Exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, owner).Error; err != nil {
					t.Fatal(err)
				}
			case "employment_inactive":
				if err := tx.Exec(`UPDATE resource_pool_profiles SET employment_status='INACTIVE' WHERE user_id=?`, owner).Error; err != nil {
					t.Fatal(err)
				}
			case "latest_role_not_pd":
				role := uuid.NewString()
				if err := tx.Exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'DEV','ACTIVE')`, role).Error; err != nil {
					t.Fatal(err)
				}
				if err := tx.Exec(`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now()+interval '1 hour')`, uuid.NewString(), owner, role).Error; err != nil {
					t.Fatal(err)
				}
			case "platform_inactive":
				if err := tx.Exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, owner).Error; err != nil {
					t.Fatal(err)
				}
			case "platform_deleted":
				if err := tx.Exec(`UPDATE users SET deleted_at=clock_timestamp() WHERE id=?`, owner).Error; err != nil {
					t.Fatal(err)
				}
			case "business_inactive":
				if err := tx.Exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, business).Error; err != nil {
					t.Fatal(err)
				}
			}
			store := NewStore(tx)
			// Check the same qualification at the roster input as well as
			// revalidation of the already locked person at task creation.
			roster, err := store.ResolveRoster(ctx, nil, replacement, []string{business})
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range roster.Owners[business] {
				if id == owner {
					t.Fatal("ineligible Owner entered new roster", scenario, roster)
				}
			}
			if scenario != "business_inactive" && (len(roster.Owners[business]) != 1 || roster.Owners[business][0] != otherOwner) {
				t.Fatal("healthy Owner lost or duplicated", roster)
			}

			lease, err := store.AcquireRunLease(ctx, runID, "qualification-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			input := CreateReviewInput{SelectionID: selection, RequirementURL: "https://codrive.test/board/" + req, CreatedAt: time.Now().UTC(), RunOwner: "qualification-worker", FencingToken: lease.FencingToken}
			events := 0
			enqueue := func(db *gorm.DB, event Event) error {
				events++
				return db.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			}
			if _, err := store.CreateReview(ctx, input, enqueue); !errors.Is(err, ErrInvalidState) {
				t.Fatalf("invalid locked Owner published: %v", err)
			}
			recovery := ResumeRunInput{RunID: runID, Owner: input.RunOwner, FencingToken: input.FencingToken, Now: func() time.Time { return input.CreatedAt }, RequirementURL: func(FrozenFacts) (string, error) { return input.RequirementURL, nil }}
			progress, err := store.ResumeRun(ctx, recovery, enqueue)
			if !errors.Is(err, ErrInvalidState) || progress.Failed != 1 || progress.Created != 0 || progress.State != "completed_with_errors" {
				t.Fatalf("recovery did not retain private generation failure: %+v %v", progress, err)
			}
			var frozen struct {
				ReviewerID         string
				MissionID          *string
				ReservationActive  bool
				AssignmentSnapshot json.RawMessage
				Diagnostic         json.RawMessage
			}
			if err := tx.Table("product_acceptance_selections").Where("id=?", selection).Take(&frozen).Error; err != nil {
				t.Fatal(err)
			}
			if frozen.ReviewerID != owner || frozen.MissionID != nil || !frozen.ReservationActive || string(frozen.AssignmentSnapshot) != `{"frozen": true}` || events != 0 {
				t.Fatalf("failed validation changed frozen assignment: %+v events=%d", frozen, events)
			}
			if len(frozen.Diagnostic) == 0 {
				t.Fatal("missing private generation diagnostic")
			}
			var published int64
			if err := tx.Table("mission_acceptance_records").Where("selection_id=?", selection).Count(&published).Error; err != nil {
				t.Fatal(err)
			}
			if published != 0 {
				t.Fatal("invalid Owner revealed a source association")
			}
			if scenario == "business_inactive" {
				if err := tx.Exec(`UPDATE business SET status='ACTIVE' WHERE id=?`, business).Error; err != nil {
					t.Fatal(err)
				}
			}
			// Explicit PMO repair keeps the random identity and original person,
			// and may designate a valid platform account without an Owner role.
			if _, err := store.OverrideSelectionAssignment(ctx, ManagementActor{UserID: replacement, CanManage: true}, OverrideAssignmentInput{SelectionID: selection, ReviewerID: replacement, Reason: "原Owner资格失效，显式指定", ExpectedVersion: 0, IdempotencyKey: "repair"}); err != nil {
				t.Fatal(err)
			}
			progress, err = store.ResumeRun(ctx, recovery, enqueue)
			if err != nil || progress.Created != 1 || progress.State != "completed" || events != 1 {
				t.Fatalf("explicit repair failed: %+v %v", progress, err)
			}
			var identity struct {
				ReviewerID          string
				EffectiveReviewerID string
				Mode                string
			}
			if err := tx.Table("product_acceptance_selections").Where("id=?", selection).Take(&identity).Error; err != nil {
				t.Fatal(err)
			}
			if identity.ReviewerID != owner || identity.EffectiveReviewerID != replacement || identity.Mode != "random" {
				t.Fatalf("repair rewrote sample identity: %+v", identity)
			}
		})
	}
}
