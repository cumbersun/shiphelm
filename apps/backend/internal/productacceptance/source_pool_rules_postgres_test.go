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
	"gorm.io/gorm/logger"
)

type poolQueryCounter struct {
	logger.Interface
	queries int
}

func (c *poolQueryCounter) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	c.queries++
}

func TestSourcePoolRulesPostgres(t *testing.T) {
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
	exec(`CREATE TEMP TABLE requirements(id uuid,requirement_no text,title text,requirement_type text,project_id uuid,lead_business_id uuid,info_review_complexity text,deleted_at timestamptz,template_name_snapshot text DEFAULT '常规需求') ON COMMIT DROP;
 CREATE TEMP TABLE projects(id uuid,space_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE business(id uuid,status text,deleted_at timestamptz,name text DEFAULT '',parent_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE spaces(id uuid,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE space_business(space_id uuid,business_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE users(id uuid,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE resource_pool_profiles(user_id uuid,in_sync_scope boolean,employment_status text) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_participants(id uuid,requirement_id uuid,user_id uuid,role_id uuid,is_primary boolean,member_type text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,title text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,assignee_user_id text,title text,status text,work_item_type text,completed_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE product_acceptance_claims(requirement_id uuid PRIMARY KEY,state text,source text,run_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE product_acceptance_snapshots(id uuid,work_item_id uuid,completed_at timestamptz) ON COMMIT DROP`)
	project, space, business, pdA, pdB, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO projects VALUES (?,?,NULL)`, project, space)
	exec(`INSERT INTO spaces VALUES (?,'ACTIVE',NULL)`, space)
	exec(`INSERT INTO business VALUES (?,'ACTIVE',NULL)`, business)
	exec(`INSERT INTO space_business VALUES (?,?,NULL)`, space, business)
	exec(`INSERT INTO roles VALUES (?,'PD','ACTIVE',NULL)`, role)
	for _, pd := range []string{pdA, pdB} {
		exec(`INSERT INTO users VALUES (?,'ACTIVE',NULL)`, pd)
		exec(`INSERT INTO resource_pool_profiles VALUES (?,true,'ACTIVE')`, pd)
	}
	completed := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	type task struct{ title, node, user, status string }
	for _, tc := range []struct {
		name, kind, state string
		tasks             []task
		count             int
	}{
		{"named takes priority", "PRODUCT", "eligible", []task{{"PD验收", "测试验证", pdA, "completed"}, {"自定义任务", "测试验证", pdB, "pending"}}, 1},
		{"incomplete named cannot use fallback", "PRODUCT", "paused", []task{{"PD验收", "测试验证", pdA, "pending"}, {"其他验收", "测试验证", pdB, "completed"}}, 1},
		{"all fallback PDs completed", "PRODUCT", "eligible", []task{{"验收A", "测试验证", pdA, "completed"}, {"验收B", "测试验证", pdB, "completed"}}, 2},
		{"one fallback PD incomplete", "PRODUCT", "paused", []task{{"验收A", "测试验证", pdA, "completed"}, {"验收B", "测试验证", pdB, "pending"}}, 2},
		{"wrong node named excluded", "PRODUCT", "paused", []task{{"PD验收", "需求设计", pdA, "completed"}}, 0},
		{"wrong node does not suppress fallback", "PRODUCT", "eligible", []task{{"PD验收", "预发验证", pdA, "pending"}, {"自定义验收", "测试验证", pdB, "completed"}}, 1},
		{"non PD not fallback", "PRODUCT", "paused", []task{{"QC测试", "测试验证", uuid.NewString(), "completed"}}, 0},
		{"non product excluded", "QUICK_OPT", "", []task{{"PD验收", "测试验证", pdA, "completed"}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := uuid.NewString()
			exec(`INSERT INTO requirements(id,requirement_no,title,requirement_type,project_id,lead_business_id,info_review_complexity,deleted_at) VALUES (?,'REQ-POOL','pool rules',?,?,?,'L2',NULL)`, req, tc.kind, project, business)
			for i, pd := range []string{pdA, pdB} {
				exec(`INSERT INTO requirement_participants VALUES (?,?,?,?,?,'PARTICIPANT',NULL)`, uuid.NewString(), req, pd, role, i == 0)
			}
			for _, task := range tc.tasks {
				node, id := uuid.NewString(), uuid.NewString()
				exec(`INSERT INTO requirement_nodes VALUES (?,?,NULL)`, node, task.node)
				var at any
				if task.status == "completed" {
					at = completed
					exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), id, completed)
				}
				exec(`INSERT INTO work_items VALUES (?,?,?,?,?,?,'task',?,NULL)`, id, req, node, task.user, task.title, task.status, at)
			}
			facts, err := NewStore(tx).RefreshRequirement(context.Background(), req, completed.Add(time.Minute), SourceOptions{Schedule: "17:00"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.state == "" {
				if facts != nil {
					t.Fatalf("unexpected candidate %+v", facts)
				}
				return
			}
			if facts == nil || facts.State != tc.state || len(facts.SourceTaskIDs) != tc.count {
				t.Fatalf("candidate=%+v expected=%s tasks=%d", facts, tc.state, tc.count)
			}
			if tc.state == "eligible" {
				exec(`UPDATE requirements SET requirement_type='QUICK_OPT' WHERE id=?`, req)
				facts, err = NewStore(tx).RefreshRequirement(context.Background(), req, completed.Add(2*time.Minute), SourceOptions{Schedule: "17:00"})
				if err != nil || facts != nil {
					t.Fatalf("type change retained pool eligibility: %+v %v", facts, err)
				}
			}
		})
	}
	t.Run("weekly scan freezes new requirements and consumes the whole pool", func(t *testing.T) {
		exec(`ALTER TABLE requirements ADD COLUMN created_by uuid;
 CREATE TEMP TABLE user_roles(id uuid,user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz) ON COMMIT DROP`)
		exec(`INSERT INTO user_roles VALUES (?,?,?,now(),NULL)`, uuid.NewString(), pdA, role)
		exec(`UPDATE requirements SET created_by=?`, pdA)
		exec(`CREATE TEMP TABLE product_acceptance_run_candidates(run_id uuid,requirement_id uuid,revision bigint,facts jsonb,qualification_hash text,PRIMARY KEY(run_id,requirement_id)) ON COMMIT DROP;
 CREATE TEMP TABLE product_acceptance_runs(id uuid PRIMARY KEY,state text,candidate_snapshot_complete boolean,initial_week_start date,cutoff_at timestamptz,config_snapshot jsonb,random_state jsonb,algorithm_version text,lease_owner text,fencing_token bigint,lease_until timestamptz,updated_at timestamptz,environment text DEFAULT 'test',policy_key text DEFAULT 'rules',created_at timestamptz DEFAULT now(),scheduled_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE product_acceptance_selections(id uuid DEFAULT gen_random_uuid(),run_id uuid,requirement_id uuid,candidate_revision bigint,role text,mode text,frozen_facts jsonb,group_counts jsonb,state text) ON COMMIT DROP`)
		// Historical product requirements without completed testing tasks must
		// not cause per-requirement source queries during the Friday request.
		for i := 0; i < 40; i++ {
			exec(`INSERT INTO requirements(id,requirement_no,title,requirement_type,project_id,lead_business_id,info_review_complexity,deleted_at,created_by) VALUES (?,'REQ-HISTORY','no testing acceptance','PRODUCT',?,?,'L2',NULL,?)`, uuid.NewString(), project, business, pdA)
		}
		var requirements []string
		for i := 0; i < 3; i++ {
			req, node, task := uuid.NewString(), uuid.NewString(), uuid.NewString()
			at := completed
			if i == 1 {
				at = time.Date(2026, 11, 1, 16, 0, 0, 0, time.UTC) // Shanghai intake boundary.
			} else if i == 2 {
				at = completed.Add(time.Minute) // Inclusive cutoff.
			}
			requirements = append(requirements, req)
			exec(`INSERT INTO requirements(id,requirement_no,title,requirement_type,project_id,lead_business_id,info_review_complexity,deleted_at,created_by) VALUES (?,'REQ-WEEKLY','weekly source','QUICK_OPT',?,?,'L2',NULL,?)`, req, project, business, pdA)
			exec(`INSERT INTO requirement_participants VALUES (?,?,?,?,true,'PARTICIPANT',NULL)`, uuid.NewString(), req, pdA, role)
			exec(`INSERT INTO requirement_nodes VALUES (?,' 测试验证 ',NULL)`, node)
			exec(`INSERT INTO work_items VALUES (?,?,?,?,'PD验收','completed','task',?,NULL)`, task, req, node, pdA, at)
			exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), task, at)
			// No source hook refresh follows this change. Friday must discover it.
			exec(`UPDATE requirements SET requirement_type='PRODUCT' WHERE id=?`, req)
		}
		// The creator may differ from the execution PD and need not have an
		// execution resource profile. The latest active role controls intake.
		creatorPD, creatorRole, olderRole := uuid.NewString(), uuid.NewString(), uuid.NewString()
		exec(`INSERT INTO users VALUES (?,'ACTIVE',NULL)`, creatorPD)
		exec(`INSERT INTO roles VALUES (?,' pd ','ACTIVE',NULL),(?,'DEV','ACTIVE',NULL)`, creatorRole, olderRole)
		exec(`INSERT INTO user_roles VALUES (?,?,?,now()-interval '1 second',NULL),(?,?,?,now(),NULL)`, uuid.NewString(), creatorPD, olderRole, uuid.NewString(), creatorPD, creatorRole)
		exec(`UPDATE requirements SET created_by=? WHERE id=?`, creatorPD, requirements[2])
		// A primary PD or PD task assignee does not qualify a non-PD creator.
		// Exercise current-role ordering, soft deletes and absent identities.
		var excluded []string
		for _, kind := range []string{"missing creator", "missing user", "no role", "non PD", "developer is requirement PD", "newer non PD", "deleted binding", "deleted role", "inactive role", "deleted user", "inactive user"} {
			creator, creatorRole, req, node, task := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO users VALUES (?,'ACTIVE',NULL)`, creator)
			exec(`INSERT INTO roles VALUES (?,'PD','ACTIVE',NULL)`, creatorRole)
			exec(`INSERT INTO user_roles VALUES (?,?,?,now(),NULL)`, uuid.NewString(), creator, creatorRole)
			exec(`INSERT INTO requirements(id,requirement_no,title,requirement_type,project_id,lead_business_id,info_review_complexity,deleted_at,created_by) VALUES (?,'REQ-NON-PD','creator role restriction','PRODUCT',?,?,'L2',NULL,?)`, req, project, business, creator)
			exec(`INSERT INTO requirement_participants VALUES (?,?,?,?,true,'PARTICIPANT',NULL)`, uuid.NewString(), req, pdA, role)
			exec(`INSERT INTO requirement_nodes VALUES (?,'测试验证',NULL)`, node)
			exec(`INSERT INTO work_items VALUES (?,?,?,?,'PD验收','completed','task',?,NULL)`, task, req, node, pdA, completed)
			exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), task, completed)
			switch kind {
			case "missing creator":
				exec(`UPDATE requirements SET created_by=NULL WHERE id=?`, req)
			case "missing user":
				exec(`DELETE FROM users WHERE id=?`, creator)
			case "no role":
				exec(`DELETE FROM user_roles WHERE user_id=?`, creator)
			case "non PD":
				exec(`UPDATE roles SET role_key='DEV' WHERE id=?`, creatorRole)
			case "developer is requirement PD":
				exec(`UPDATE roles SET role_key='DEV' WHERE id=?`, creatorRole)
				exec(`INSERT INTO resource_pool_profiles VALUES (?,true,'ACTIVE')`, creator)
				exec(`UPDATE requirement_participants SET user_id=? WHERE requirement_id=?`, creator, req)
				exec(`UPDATE work_items SET assignee_user_id=? WHERE requirement_id=?`, creator, req)
			case "newer non PD":
				other := uuid.NewString()
				exec(`INSERT INTO roles VALUES (?,'DEV','ACTIVE',NULL)`, other)
				exec(`INSERT INTO user_roles VALUES (?,?,?,now()+interval '1 second',NULL)`, uuid.NewString(), creator, other)
			case "deleted binding":
				exec(`UPDATE user_roles SET deleted_at=now() WHERE user_id=?`, creator)
			case "deleted role":
				exec(`UPDATE roles SET deleted_at=now() WHERE id=?`, creatorRole)
			case "inactive role":
				exec(`UPDATE roles SET status='INACTIVE' WHERE id=?`, creatorRole)
			case "deleted user":
				exec(`UPDATE users SET deleted_at=now() WHERE id=?`, creator)
			case "inactive user":
				exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, creator)
			}
			excluded = append(excluded, req)
		}
		config, err := json.Marshal(SourceOptions{SpaceIDs: []string{space}, Schedule: "17:00"})
		if err != nil {
			t.Fatal(err)
		}
		run := uuid.NewString()
		exec(`INSERT INTO product_acceptance_runs(id,state,candidate_snapshot_complete,initial_week_start,cutoff_at,config_snapshot,random_state,algorithm_version,lease_owner,fencing_token,lease_until,updated_at) VALUES (?,'snapshotting',false,'2026-11-02',?,?::jsonb,'{"Seed":7}',?,'weekly-worker',1,clock_timestamp()+interval '1 hour',clock_timestamp())`, run, completed.Add(time.Minute), string(config), AlgorithmVersion)
		counter := &poolQueryCounter{Interface: logger.Default}
		store := &Store{db: tx.Session(&gorm.Session{Logger: counter}), inTx: true, now: func() time.Time { return completed.Add(2 * time.Minute) }}
		// A legacy process may still hold the retired source advisory lock.
		// Weekly intake must no longer wait for it.
		blocker := db.Begin()
		if blocker.Error != nil {
			t.Fatal(blocker.Error)
		}
		defer blocker.Rollback()
		if err := blocker.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "product_acceptance/"+requirements[0]).Error; err != nil {
			t.Fatal(err)
		}
		freezeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		count, err := store.FreezeRun(freezeCtx, run, "weekly-worker", 1)
		if err := blocker.Rollback().Error; err != nil {
			t.Fatal(err)
		}
		if err != nil || count != 3 {
			t.Fatalf("Friday scan missed uncached requirements: count=%d err=%v", count, err)
		}
		var excludedClaims int64
		if err := tx.Table("product_acceptance_claims").Where("requirement_id IN ?", excluded).Count(&excludedClaims).Error; err != nil || excludedClaims != 0 {
			t.Fatalf("non-PD creators acquired participation claims: count=%d err=%v", excludedClaims, err)
		}
		if counter.queries > 150 {
			t.Fatalf("Friday scan queried unrelated history individually: %d queries for 3 eligible requirements", counter.queries)
		}
		t.Logf("Friday freeze: %d queries for 3 eligible requirements plus 40 unrelated historical requirements", counter.queries)
		// Changes after freezing must not change this week's sample.
		for _, req := range requirements {
			exec(`UPDATE requirements SET requirement_type='QUICK_OPT' WHERE id=?`, req)
		}
		exec(`UPDATE user_roles SET deleted_at=now() WHERE user_id IN (?,?)`, pdA, creatorPD)
		if count, err := store.FreezeRun(context.Background(), run, "weekly-worker", 1); err != nil || count != 3 {
			t.Fatalf("recovery replaced frozen pool: count=%d err=%v", count, err)
		}
		if err := store.SampleRun(context.Background(), run, "weekly-worker", 1); err != nil {
			t.Fatal(err)
		}
		var committed, notSelected int64
		if err := tx.Table("product_acceptance_claims").Where("run_id=? AND state='committed'", run).Count(&committed).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Table("product_acceptance_selections").Where("run_id=? AND mode='not_selected'", run).Count(&notSelected).Error; err != nil {
			t.Fatal(err)
		}
		if committed != 3 || notSelected == 0 {
			t.Fatalf("whole pool not consumed: committed=%d unselected=%d", committed, notSelected)
		}
		for _, req := range requirements {
			exec(`UPDATE requirements SET requirement_type='PRODUCT' WHERE id=?`, req)
		}
		exec(`UPDATE user_roles SET deleted_at=NULL WHERE user_id IN (?,?)`, pdA, creatorPD)
		count, err = store.freezeWeeklyRequirements(context.Background(), Run{ID: uuid.NewString(), Environment: "test", PolicyKey: "rules", ConfigSnapshot: config, InitialWeekStart: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), CutoffAt: completed.AddDate(0, 0, 7)})
		if err != nil || count != 0 {
			t.Fatalf("historical pool re-entered: count=%d err=%v", count, err)
		}
	})
}
