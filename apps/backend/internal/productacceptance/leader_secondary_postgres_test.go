package productacceptance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestSecondaryLeaderTaskGenerationPostgres(t *testing.T) {
	for _, scenario := range []string{"secondary override", "root fallback", "secondary same as owner"} {
		t.Run(scenario, func(t *testing.T) {
			db := productionFlowDB(t)
			exec := func(q string, args ...any) { t.Helper(); compactExec(t, db, q, args...) }
			ctx := context.Background()
			role := uuid.NewString()
			exec("INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')", role)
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
			root, owner, parentLeader, childLeader := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			if scenario == "secondary same as owner" {
				childLeader = owner
			}
			exec("INSERT INTO business(id,status) VALUES (?,'ACTIVE')", root)
			exec("UPDATE business SET parent_id=? WHERE id=?", root, facts.BusinessID)
			for _, id := range []string{owner, parentLeader} {
				exec("INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE')", id, "secondary-"+id)
			}
			if childLeader != owner {
				exec("INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE')", childLeader, "secondary-"+childLeader)
			}
			exec("INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')", owner)
			exec("INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())", uuid.NewString(), owner, role)
			exec("INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)", owner, facts.BusinessID, facts.SpaceID)
			exec("INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)", owner, facts.BusinessID)
			mapping := map[string][]string{"secondary-" + parentLeader: {root}}
			wantLeader := parentLeader
			if scenario != "root fallback" {
				mapping["secondary-"+childLeader] = []string{facts.BusinessID}
				wantLeader = childLeader
			}
			config, _ := json.Marshal(map[string]any{"WeeklyPool": true, "SpaceIDs": []string{facts.SpaceID}, "Schedule": "17:00", "LeaderBusinesses": mapping})
			run, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + uuid.NewString(), InitialWeekStart: "2026-11-16", ScheduledAt: cutoff, ConfigSnapshot: config, Seed: 31}, "worker", time.Minute, nil)
			if err != nil {
				t.Fatal("freeze", err)
			}
			if err := store.SampleRun(ctx, run.ID, "worker", run.FencingToken); err != nil {
				t.Fatal("sample", err)
			}
			progress, err := store.ResumeRun(ctx, ResumeRunInput{RunID: run.ID, Owner: "worker", FencingToken: run.FencingToken, Now: store.now, RequirementURL: func(FrozenFacts) (string, error) { return "https://codrive.test/board/" + req, nil }}, func(tx *gorm.DB, e Event) error {
				return tx.Exec("INSERT INTO acceptance_test_events(id) VALUES (?)", e.ID).Error
			})
			if err != nil || progress.State != "completed" {
				t.Fatal(progress, err)
			}
			var leaderTasks []struct{ AssigneeUserID string }
			if err := db.Raw("SELECT mm.user_id AS assignee_user_id FROM missions m JOIN mission_acceptance_records r ON r.mission_id=m.id JOIN mission_members mm ON mm.mission_id=m.id AND mm.member_type='OWNER' AND mm.deleted_at IS NULL WHERE r.requirement_id=? AND r.role='leader' AND m.deleted_at IS NULL", req).Scan(&leaderTasks).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "secondary same as owner" {
				if len(leaderTasks) != 0 || notices != 1 {
					t.Fatal("secondary Leader must deduplicate with Owner", leaderTasks, notices)
				}
			} else if len(leaderTasks) != 1 || leaderTasks[0].AssigneeUserID != wantLeader || notices != 2 {
				t.Fatal("wrong generated Leader task or notifications", leaderTasks, wantLeader, notices)
			}
		})
	}
}
