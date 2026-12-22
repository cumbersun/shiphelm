package productacceptance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestMissingOwnerFailsWithoutPMOFallbackPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, scenario := range []string{"empty roster", "only execution PD"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(q string, args ...any) { t.Helper(); compactExec(t, tx, q, args...) }
			ctx := context.Background()
			store := NewStore(tx)
			cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return cutoff }
			req, pd := seedManagementCandidate(t, tx, store)
			var facts struct{ BusinessID, SpaceID string }
			if err := tx.Raw(`SELECT r.lead_business_id AS business_id,p.space_id FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?`, req).Scan(&facts).Error; err != nil {
				t.Fatal(err)
			}
			// An active requirement PMO exists: Owner absence must still fail.
			pmo, role, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, pmo, reviewer)
			exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PMO','ACTIVE')`, role)
			exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type) VALUES (?,?,?,?,'PARTICIPANT')`, uuid.NewString(), req, pmo, role)
			cfg, _ := json.Marshal(SourceOptions{SpaceIDs: []string{facts.SpaceID}, Schedule: "17:00"})
			run, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + "owner-missing", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: cfg, Seed: 7}, "owner-test", time.Minute, nil)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "only execution PD" {
				var roster ReviewerRoster
				if err := json.Unmarshal(run.ReviewerRoster, &roster); err != nil {
					t.Fatal(err)
				}
				roster.Owners[facts.BusinessID] = []string{pd}
				roster.OwnerIdentities[facts.BusinessID] = []OwnerIdentity{{UserID: pd, SpaceID: facts.SpaceID}}
				body, _ := json.Marshal(roster)
				exec(`UPDATE product_acceptance_runs SET reviewer_roster=?::jsonb WHERE id=?`, string(body), run.ID)
			}
			input := ResumeRunInput{RunID: run.ID, Owner: "owner-test", FencingToken: run.FencingToken, Now: func() time.Time { return cutoff }, RequirementURL: func(FrozenFacts) (string, error) { return "https://codrive.test/requirement", nil }}
			var events int
			write := func(bound *gorm.DB, e Event) error {
				events++
				return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
			}
			for attempt := 0; attempt < 2; attempt++ {
				progress, err := store.ResumeRun(ctx, input, write)
				if err == nil || !strings.Contains(err.Error(), "no_non_self_owner") || progress.Created != 0 || progress.Failed != 1 || progress.State != "completed_with_errors" {
					t.Fatal("missing Owner must remain a recoverable creation failure", progress, err)
				}
			}
			var selection struct {
				SelectionRecord
				ReservationActive bool
				Diagnostic        json.RawMessage
			}
			if err := tx.Table("product_acceptance_selections").Where("run_id=? AND role='owner'", run.ID).Take(&selection).Error; err != nil {
				t.Fatal(err)
			}
			if selection.State != "error" || selection.ReviewerID != nil || selection.AssignmentState != nil || selection.ReservationActive || selection.MissionID != nil || !strings.Contains(string(selection.Diagnostic), "no_non_self_owner") || events != 0 {
				t.Fatalf("unexpected fallback/side effects: %+v events=%d", selection, events)
			}
			var claims int64
			if err := tx.Table("product_acceptance_claims").Where("requirement_id=? AND run_id=? AND state='committed'", req, run.ID).Count(&claims).Error; err != nil || claims != 1 {
				t.Fatal("failed creation lost draw deduplication", claims, err)
			}
			// Repair the original selection explicitly; never re-freeze/re-draw.
			if _, err := store.OverrideSelectionAssignment(ctx, ManagementActor{UserID: pmo, CanManage: true}, OverrideAssignmentInput{SelectionID: selection.ID, ReviewerID: reviewer, Reason: "assign missing Owner", IdempotencyKey: "owner-repair", ExpectedVersion: 0}); err != nil {
				t.Fatal(err)
			}
			progress, err := store.ResumeRun(ctx, input, write)
			if err != nil || progress.Created != 1 || progress.Failed != 0 || progress.State != "completed" || events != 1 {
				t.Fatal("explicit repair could not resume original selection", progress, events, err)
			}
		})
	}
}

// Successful creation fixtures need a qualified Owner, rather than relying on
// the removed PMO fallback to manufacture an assignee.
func seedQualifiedReviewOwner(t *testing.T, db *gorm.DB, business, space string) string {
	t.Helper()
	user, role := uuid.NewString(), uuid.NewString()
	compactExec(t, db, `INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, user)
	compactExec(t, db, `INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, role)
	compactExec(t, db, `INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())`, uuid.NewString(), user, role)
	compactExec(t, db, `INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, user)
	compactExec(t, db, `INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, user, business)
	compactExec(t, db, `INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, user, business, space)
	return user
}

func seedQualifiedReviewOwnerForRequirement(t *testing.T, db *gorm.DB, req string) {
	t.Helper()
	var facts struct{ BusinessID, SpaceID string }
	if err := db.Raw(`SELECT r.lead_business_id AS business_id,p.space_id FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?`, req).Scan(&facts).Error; err != nil {
		t.Fatal(err)
	}
	seedQualifiedReviewOwner(t, db, facts.BusinessID, facts.SpaceID)
}
