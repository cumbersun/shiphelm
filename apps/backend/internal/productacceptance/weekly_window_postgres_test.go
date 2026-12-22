package productacceptance

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// All fixtures are temporary tables in a rolled-back local transaction.
func TestWeeklyWindowPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_POOL_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL test database")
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
	for _, scenario := range []string{"first", "next", "missed-week", "failed-freeze", "empty-pool", "generation-failed"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(query string, args ...any) {
				t.Helper()
				if err := tx.Exec(query, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE TEMP TABLE product_acceptance_runs(id uuid PRIMARY KEY,environment text,policy_key text,cutoff_at timestamptz,candidate_snapshot_complete boolean,state text,created_at timestamptz);
CREATE TEMP TABLE product_acceptance_run_candidates(run_id uuid,requirement_id uuid,revision bigint,facts jsonb,qualification_hash text);
CREATE TEMP TABLE product_acceptance_claims(requirement_id uuid PRIMARY KEY,source text,run_id uuid,state text);
CREATE TEMP TABLE requirements(id uuid PRIMARY KEY,requirement_no text,title text,requirement_type text,project_id uuid,lead_business_id uuid,info_review_complexity text,deleted_at timestamptz,created_by uuid,template_name_snapshot text DEFAULT '常规需求');
CREATE TEMP TABLE projects(id uuid,space_id uuid,deleted_at timestamptz);
CREATE TEMP TABLE business(id uuid,status text,deleted_at timestamptz,name text DEFAULT '',parent_id uuid);
CREATE TEMP TABLE spaces(id uuid,status text,deleted_at timestamptz);
CREATE TEMP TABLE space_business(space_id uuid,business_id uuid,deleted_at timestamptz);
CREATE TEMP TABLE users(id uuid,status text,deleted_at timestamptz);
CREATE TEMP TABLE resource_pool_profiles(user_id uuid,in_sync_scope boolean,employment_status text);
CREATE TEMP TABLE user_roles(id uuid,user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz);
CREATE TEMP TABLE roles(id uuid,role_key text,status text,deleted_at timestamptz);
CREATE TEMP TABLE requirement_participants(id uuid,requirement_id uuid,user_id uuid,role_id uuid,is_primary boolean,member_type text,deleted_at timestamptz);
CREATE TEMP TABLE requirement_nodes(id uuid,title text,deleted_at timestamptz);
CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,assignee_user_id text,title text,status text,work_item_type text,completed_at timestamptz,deleted_at timestamptz);
CREATE TEMP TABLE product_acceptance_snapshots(id uuid,work_item_id uuid,completed_at timestamptz);`)
			initial := time.Date(2026, 11, 2, 0, 0, 0, 0, shanghai())
			previous := time.Date(2026, 11, 6, 17, 0, 0, 0, shanghai())
			cutoff := previous.AddDate(0, 0, 7)
			start := previous
			if scenario == "missed-week" {
				cutoff = cutoff.AddDate(0, 0, 7)
			}
			if scenario == "first" || scenario == "failed-freeze" {
				start = initial
			}
			insertRun := func(env, policy string, at time.Time, frozen bool, state string) string {
				id := uuid.NewString()
				exec(`INSERT INTO product_acceptance_runs VALUES (?,?,?,?,?,?,now())`, id, env, policy, at, frozen, state)
				return id
			}
			previousRunID := ""
			if scenario != "first" {
				state := "completed"
				if scenario == "generation-failed" {
					state = "completed_with_errors"
				}
				previousRunID = insertRun("production", "weekly", previous, scenario != "failed-freeze", state)
			}
			// Other scopes, unfinished snapshots and future runs cannot advance intake.
			insertRun("test", "weekly", cutoff.Add(-time.Hour), true, "completed")
			insertRun("production", "other", cutoff.Add(-time.Hour), true, "completed")
			insertRun("production", "weekly", cutoff.Add(-time.Hour), false, "snapshotting")
			insertRun("production", "weekly", cutoff.AddDate(0, 0, 7), true, "completed")
			project, space, business, pd, role, node := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO projects VALUES (?,?,NULL)`, project, space)
			exec(`INSERT INTO spaces VALUES (?,'ACTIVE',NULL)`, space)
			exec(`INSERT INTO business VALUES (?,'ACTIVE',NULL)`, business)
			exec(`INSERT INTO space_business VALUES (?,?,NULL)`, space, business)
			exec(`INSERT INTO users VALUES (?,'ACTIVE',NULL)`, pd)
			exec(`INSERT INTO resource_pool_profiles VALUES (?,true,'ACTIVE')`, pd)
			exec(`INSERT INTO roles VALUES (?,'PD','ACTIVE',NULL)`, role)
			exec(`INSERT INTO user_roles VALUES (?,?,?,now(),NULL)`, uuid.NewString(), pd, role)
			exec(`INSERT INTO requirement_nodes VALUES (?,'测试验证',NULL)`, node)
			want := map[string]bool{}
			for i, at := range []time.Time{start.Add(-time.Microsecond), start, previous.Add(time.Hour), cutoff, cutoff.Add(time.Microsecond), cutoff.Add(-time.Hour)} {
				req, task := uuid.NewString(), uuid.NewString()
				exec(`INSERT INTO requirements VALUES (?,'REQ-WINDOW','window','PRODUCT',?,?,'L2',NULL,?)`, req, project, business, pd)
				exec(`INSERT INTO requirement_participants VALUES (?,?,?,?,true,'PARTICIPANT',NULL)`, uuid.NewString(), req, pd, role)
				exec(`INSERT INTO work_items VALUES (?,?,?,?,'PD验收','completed','task',?,NULL)`, task, req, node, pd, at)
				exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), task, at)
				if i == 0 && previousRunID != "" && scenario != "empty-pool" && !at.Before(initial) {
					// This old cycle was actually observed but failed eligibility.
					facts, err := NewStore(tx).RefreshRequirement(context.Background(), req, previous, SourceOptions{SpaceIDs: []string{space}, Schedule: "17:00"})
					if err != nil {
						t.Fatal(err)
					}
					facts.State = "quarantined"
					facts.Reason = "grade_invalid"
					raw, err := json.Marshal(facts)
					if err != nil {
						t.Fatal(err)
					}
					exec(`INSERT INTO product_acceptance_run_candidates VALUES (?,?,1,?::jsonb,'')`, previousRunID, req, string(raw))
				}
				if i == 5 {
					exec(`INSERT INTO product_acceptance_claims VALUES (?,'manual',NULL,'committed')`, req)
				} else if !at.Before(start) && !at.After(cutoff) || i == 0 && scenario == "empty-pool" {
					want[req] = true
				}
			}
			config, _ := json.Marshal(SourceOptions{SpaceIDs: []string{space}, Schedule: "17:00"})
			run := Run{ID: uuid.NewString(), Environment: "production", PolicyKey: "weekly", InitialWeekStart: initial, ScheduledAt: cutoff, CutoffAt: cutoff, ConfigSnapshot: config}
			store := &Store{db: tx, inTx: true, now: func() time.Time { return cutoff }}
			count, err := store.freezeWeeklyRequirements(context.Background(), run)
			if err != nil {
				t.Fatal(err)
			}
			var pool []RunCandidate
			if err := tx.Where("run_id=?", run.ID).Find(&pool).Error; err != nil {
				t.Fatal(err)
			}
			if count != len(want) || len(pool) != len(want) {
				t.Fatalf("intake count=%d pool=%d want=%d", count, len(pool), len(want))
			}
			for _, candidate := range pool {
				if !want[candidate.RequirementID] {
					t.Fatalf("outside-window or previously claimed requirement entered pool: %s", candidate.RequirementID)
				}
			}
		})
	}
}
