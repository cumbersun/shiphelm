package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestSameOwnerLeaderReviewPostgres(t *testing.T) {
	for _, scenario := range []string{"same reviewer", "different reviewers", "leader only", "owner creation retry"} {
		t.Run(scenario, func(t *testing.T) {
			db := productionFlowDB(t)
			exec := func(q string, args ...any) {
				t.Helper()
				if err := db.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec("INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')", uuid.NewString())
			ctx := context.Background()
			notices := 0
			store := NewStore(db).WithTaskCreated(func(*model.Mission, []model.MissionMember) { notices++ })
			cutoff := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return cutoff.Add(time.Minute) }
			req, _ := seedManagementCandidate(t, db, store)
			exec("UPDATE requirements SET info_review_complexity='L4' WHERE id=?", req)
			facts, err := store.RefreshRequirement(ctx, req, store.now(), SourceOptions{})
			if err != nil || facts == nil {
				t.Fatal(facts, err)
			}
			owner, leader, role := uuid.NewString(), uuid.NewString(), uuid.NewString()
			if scenario != "different reviewers" {
				leader = owner
			}
			key := "same-reviewer-" + leader
			exec("INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')", role)
			exec("INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE')", owner, "same-reviewer-"+owner)
			if leader != owner {
				exec("INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE')", leader, key)
			}
			exec("INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')", owner)
			exec("INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())", uuid.NewString(), owner, role)
			exec("INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)", owner, facts.BusinessID, facts.SpaceID)
			exec("INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)", owner, facts.BusinessID)
			config, _ := json.Marshal(map[string]any{"WeeklyPool": true, "SpaceIDs": []string{facts.SpaceID}, "Schedule": "17:00", "LeaderBusinesses": map[string][]string{key: {facts.BusinessID}}})
			run, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + uuid.NewString(), InitialWeekStart: "2026-11-16", ScheduledAt: cutoff, ConfigSnapshot: config, Seed: 31}, "worker", time.Minute, nil)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "leader only" {
				// Seed a valid independent sampling outcome before identities are locked.
				frozen, _ := json.Marshal(facts)
				for _, r := range []Role{Owner, Leader} {
					mode, state := "not_selected", "not_selected"
					if r == Leader {
						mode, state = "random", "selected"
					}
					exec("INSERT INTO product_acceptance_selections(run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,state) VALUES (?,?,1,?,?,?::jsonb,'{}',?)", run.ID, req, r, mode, string(frozen), state)
				}
				exec("UPDATE product_acceptance_claims SET state='committed' WHERE run_id=?", run.ID)
				exec("UPDATE product_acceptance_runs SET state='sampled' WHERE id=?", run.ID)
			} else if err := store.SampleRun(ctx, run.ID, "worker", run.FencingToken); err != nil {
				t.Fatal(err)
			}
			var initialEvents int64
			if err := db.Table("acceptance_test_events").Count(&initialEvents).Error; err != nil {
				t.Fatal(err)
			}
			failOwner := scenario == "owner creation retry"
			writer := func(tx *gorm.DB, e Event) error {
				if failOwner {
					return errors.New("injected owner event failure")
				}
				return tx.Exec("INSERT INTO acceptance_test_events(id) VALUES (?)", e.ID).Error
			}
			input := ResumeRunInput{RunID: run.ID, Owner: "worker", FencingToken: run.FencingToken, Now: store.now, RequirementURL: func(FrozenFacts) (string, error) { return "https://codrive.test/board/" + req, nil }}
			progress, err := store.ResumeRun(ctx, input, writer)
			if failOwner {
				if err == nil {
					t.Fatal("owner failure must remain recoverable")
				}
				var created int64
				db.Table("mission_acceptance_records").Where("requirement_id=?", req).Count(&created)
				if created != 0 {
					t.Fatalf("Leader must wait for failed Owner, got %d tasks", created)
				}
				failOwner = false
				progress, err = store.ResumeRun(ctx, input, writer)
			}
			if err != nil || progress.State != "completed" {
				t.Fatal(progress, err)
			}
			var roles []Role
			if err := db.Table("mission_acceptance_records").Where("requirement_id=?", req).Order("role").Pluck("role", &roles).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "different reviewers" {
				if len(roles) != 2 {
					t.Fatalf("different reviewers need both tasks: %v", roles)
				}
			} else if scenario == "leader only" {
				if len(roles) != 1 || roles[0] != Leader {
					t.Fatalf("Leader-only sample must remain: %v", roles)
				}
			} else {
				if len(roles) != 1 || roles[0] != Owner {
					t.Fatalf("same reviewer must only receive Owner task: %v", roles)
				}
				var selected SelectionRecord
				if err := db.Where("run_id=? AND role='leader'", run.ID).Take(&selected).Error; err != nil {
					t.Fatal(err)
				}
				if selected.AssignmentReason == nil || *selected.AssignmentReason != "leader_same_as_owner" || selected.MissionID != nil {
					t.Fatalf("missing durable skip: %+v", selected)
				}
				exec("UPDATE product_acceptance_runs SET state='completed_with_errors' WHERE id=?", run.ID)
				assignment, err := store.AssignSelection(ctx, selected.ID, ReviewerRoster{}, "worker", run.FencingToken, store.now())
				if err != nil || !assignment.Skipped {
					t.Fatal("retry lost skip", assignment, err)
				}
			}
			if notices != len(roles) {
				t.Fatalf("unexpected task notifications: %d for %d tasks", notices, len(roles))
			}
			var events int64
			if err := db.Table("acceptance_test_events").Count(&events).Error; err != nil {
				t.Fatal(err)
			}
			if events-initialEvents != int64(len(roles)) {
				t.Fatalf("unexpected task events: %d for %d tasks", events, len(roles))
			}
			replay, err := store.ResumeRun(ctx, input, writer)
			if err != nil || replay.Created != 0 || notices != len(roles) {
				t.Fatal("completed replay created tasks", replay, err)
			}
		})
	}
}
