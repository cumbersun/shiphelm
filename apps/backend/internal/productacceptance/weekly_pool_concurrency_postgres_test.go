package productacceptance

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

// Uses two actual connections to a guarded, dedicated local fixture database.
// No production task hooks, global locks or sleeps are involved.
func TestWeeklyPoolLateCompletionCommitPostgres(t *testing.T) {
	for _, scenario := range []string{"first-empty-window", "already-observed-incomplete", "multiple-empty-windows", "pagination", "observed-ineligible", "legacy-observation"} {
		t.Run(scenario, func(t *testing.T) { runLateCompletionCommit(t, scenario) })
	}
}

func runLateCompletionCommit(t *testing.T, scenario string) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_CONCURRENCY_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated product_acceptance_concurrency_ database")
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
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_concurrency_") {
		t.Fatal("dedicated concurrency database required", name, err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE product_acceptance_runs(id uuid PRIMARY KEY,environment text,policy_key text,cutoff_at timestamptz,candidate_snapshot_complete boolean,state text,created_at timestamptz);
CREATE TABLE product_acceptance_run_candidates(run_id uuid,requirement_id uuid,revision bigint,facts jsonb,qualification_hash text);
CREATE TABLE product_acceptance_claims(requirement_id uuid PRIMARY KEY,source text,run_id uuid,state text);
CREATE TABLE requirements(id uuid PRIMARY KEY,requirement_no text,title text,requirement_type text,project_id uuid,lead_business_id uuid,info_review_complexity text,deleted_at timestamptz,created_by uuid,template_name_snapshot text DEFAULT '常规需求');
CREATE TABLE projects(id uuid,space_id uuid,deleted_at timestamptz);
CREATE TABLE business(id uuid,status text,deleted_at timestamptz,name text DEFAULT '',parent_id uuid);
CREATE TABLE spaces(id uuid,status text,deleted_at timestamptz);
CREATE TABLE space_business(space_id uuid,business_id uuid,deleted_at timestamptz);
CREATE TABLE users(id uuid,status text,deleted_at timestamptz);
CREATE TABLE resource_pool_profiles(user_id uuid,in_sync_scope boolean,employment_status text);
CREATE TABLE user_roles(id uuid,user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz);
CREATE TABLE roles(id uuid,role_key text,status text,deleted_at timestamptz);
CREATE TABLE requirement_participants(id uuid,requirement_id uuid,user_id uuid,role_id uuid,is_primary boolean,member_type text,deleted_at timestamptz);
CREATE TABLE requirement_nodes(id uuid,title text,deleted_at timestamptz);
CREATE TABLE work_items(id uuid,requirement_id text,requirement_node_id text,assignee_user_id text,title text,status text,work_item_type text,completed_at timestamptz,deleted_at timestamptz);
CREATE TABLE product_acceptance_snapshots(id uuid,work_item_id uuid,completed_at timestamptz);`)
	defer db.Exec(`DROP TABLE product_acceptance_snapshots,work_items,requirement_nodes,requirement_participants,user_roles,roles,resource_pool_profiles,users,space_business,spaces,business,projects,requirements,product_acceptance_claims,product_acceptance_run_candidates,product_acceptance_runs`)
	req, project, space, business, pd, role, node, task := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	completed := cutoff.Add(-time.Second)
	exec(`INSERT INTO projects VALUES (?,?,NULL)`, project, space)
	exec(`INSERT INTO spaces VALUES (?,'ACTIVE',NULL)`, space)
	exec(`INSERT INTO business VALUES (?,'ACTIVE',NULL)`, business)
	exec(`INSERT INTO space_business VALUES (?,?,NULL)`, space, business)
	exec(`INSERT INTO users VALUES (?,'ACTIVE',NULL)`, pd)
	exec(`INSERT INTO resource_pool_profiles VALUES (?,true,'ACTIVE')`, pd)
	exec(`INSERT INTO roles VALUES (?,'PD','ACTIVE',NULL)`, role)
	exec(`INSERT INTO user_roles VALUES (?,?,?,now(),NULL)`, uuid.NewString(), pd, role)
	exec(`INSERT INTO requirement_nodes VALUES (?,'测试验证',NULL)`, node)
	exec(`INSERT INTO requirements VALUES (?,'REQ-AUDIT','late commit','PRODUCT',?,?,'L2',NULL,?)`, req, project, business, pd)
	exec(`INSERT INTO requirement_participants VALUES (?,?,?,?,true,'PARTICIPANT',NULL)`, uuid.NewString(), req, pd, role)
	exec(`INSERT INTO work_items VALUES (?,?,?,?,'PD验收','pending','task',NULL,NULL)`, task, req, node, pd)
	exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), task, completed)
	if scenario == "already-observed-incomplete" {
		other := uuid.NewString()
		exec(`INSERT INTO work_items VALUES (?,?,?,?,'PD验收','completed','task',?,NULL)`, other, req, node, pd, completed.Add(time.Millisecond))
		exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), other, completed.Add(time.Millisecond))
	}
	if scenario == "pagination" {
		// The late requirement sorts before every visible row, behind the first cursor.
		oldReq := req
		req = "00000000-0000-0000-0000-000000000001"
		exec(`UPDATE requirements SET id=? WHERE id=?`, req, oldReq)
		exec(`UPDATE requirement_participants SET requirement_id=? WHERE requirement_id=?`, req, oldReq)
		exec(`UPDATE work_items SET requirement_id=? WHERE requirement_id=?`, req, oldReq)
		for i := 0; i < 201; i++ {
			otherReq, otherTask := uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO requirements VALUES (?,'REQ-PAGE','page','PRODUCT',?,?,'L2',NULL,?)`, otherReq, project, business, pd)
			exec(`INSERT INTO requirement_participants VALUES (?,?,?,?,true,'PARTICIPANT',NULL)`, uuid.NewString(), otherReq, pd, role)
			exec(`INSERT INTO work_items VALUES (?,?,?,?,'PD验收','completed','task',?,NULL)`, otherTask, otherReq, node, pd, completed)
			exec(`INSERT INTO product_acceptance_snapshots VALUES (?,?,?)`, uuid.NewString(), otherTask, completed)
		}
	}
	cfg, _ := json.Marshal(SourceOptions{SpaceIDs: []string{space}, Schedule: "17:00"})
	store := NewStore(db)
	store.now = func() time.Time { return cutoff }
	first := Run{ID: uuid.NewString(), Environment: "production", PolicyKey: "weekly", InitialWeekStart: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), ScheduledAt: cutoff, CutoffAt: cutoff, ConfigSnapshot: cfg}
	writer := db.Begin()
	if writer.Error != nil {
		t.Fatal(writer.Error)
	}
	defer writer.Rollback()
	if err := writer.Exec(`UPDATE work_items SET status='completed',completed_at=? WHERE id=?`, completed, task).Error; err != nil {
		t.Fatal(err)
	}
	alreadyCompleted := scenario == "observed-ineligible" || scenario == "legacy-observation"
	if alreadyCompleted {
		if err := writer.Commit().Error; err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE requirements SET info_review_complexity='L1' WHERE id=?`, req)
	}
	committedDuringPage := false
	if scenario == "pagination" {
		err := db.Callback().Row().After("gorm:row").Register("complete_after_page_snapshot", func(query *gorm.DB) {
			if !committedDuringPage && strings.Contains(query.Statement.SQL.String(), "ORDER BY r.id LIMIT 200") {
				if err := writer.Commit().Error; err != nil {
					t.Fatal(err)
				}
				committedDuringPage = true
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Callback().Row().Remove("complete_after_page_snapshot")
	}
	var firstCount int
	err = store.Transaction(context.Background(), func(tx *Store) error {
		var e error
		firstCount, e = tx.freezeWeeklyRequirements(context.Background(), first)
		return e
	})
	wantFirst := 0
	if scenario == "pagination" {
		wantFirst = 201
	}
	if err != nil || firstCount != wantFirst {
		t.Fatal("first scan should not see uncommitted completion", firstCount, err)
	}
	exec(`INSERT INTO product_acceptance_runs VALUES (?,?,?,?,true,'completed',now())`, first.ID, first.Environment, first.PolicyKey, cutoff)
	if scenario == "multiple-empty-windows" {
		middle := first
		middle.ID = uuid.NewString()
		middle.CutoffAt = cutoff.AddDate(0, 0, 7)
		middle.ScheduledAt = middle.CutoffAt
		var middleCount int
		err = store.Transaction(context.Background(), func(tx *Store) error {
			var e error
			middleCount, e = tx.freezeWeeklyRequirements(context.Background(), middle)
			return e
		})
		if err != nil || middleCount != 0 {
			t.Fatal("intermediate empty window", middleCount, err)
		}
		exec(`INSERT INTO product_acceptance_runs VALUES (?,?,?,?,true,'completed',now())`, middle.ID, middle.Environment, middle.PolicyKey, middle.CutoffAt)
	}
	if !committedDuringPage && !alreadyCompleted {
		if err := writer.Commit().Error; err != nil {
			t.Fatal(err)
		}
	}
	if alreadyCompleted {
		exec(`UPDATE requirements SET info_review_complexity='L2' WHERE id=?`, req)
		if scenario == "legacy-observation" {
			exec(`UPDATE product_acceptance_run_candidates SET facts=facts-'completionObservation' WHERE run_id=?`, first.ID)
		}
	}
	facts, err := store.RefreshRequirement(context.Background(), req, cutoff.Add(time.Minute), SourceOptions{SpaceIDs: []string{space}, Schedule: "17:00"})
	if err != nil || facts == nil || facts.State != "eligible" {
		t.Fatal("committed completion should qualify", facts, err)
	}
	next := first
	next.ID = uuid.NewString()
	next.CutoffAt = cutoff.AddDate(0, 0, 7)
	next.ScheduledAt = next.CutoffAt
	if scenario == "multiple-empty-windows" {
		next.CutoffAt = cutoff.AddDate(0, 0, 14)
		next.ScheduledAt = next.CutoffAt
	}
	var count int
	err = store.Transaction(context.Background(), func(tx *Store) error {
		var e error
		count, e = tx.freezeWeeklyRequirements(context.Background(), next)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	wantCount := 1
	if scenario == "observed-ineligible" {
		wantCount = 0
	}
	if count != wantCount {
		t.Fatalf("eligible completion permanently missed: first scan=%d next scan=%d completion=%s prior cutoff=%s", firstCount, count, completed, cutoff)
	}
	var claimCount int64
	if err := db.Table("product_acceptance_claims").Where("requirement_id=?", req).Count(&claimCount).Error; err != nil || claimCount != int64(wantCount) {
		t.Fatal("late completion participation", claimCount, err)
	}
	// A later scan cannot consume it again, including when not selected yet.
	later := next
	later.ID = uuid.NewString()
	later.CutoffAt = next.CutoffAt.AddDate(0, 0, 7)
	later.ScheduledAt = later.CutoffAt
	err = store.Transaction(context.Background(), func(tx *Store) error {
		var e error
		count, e = tx.freezeWeeklyRequirements(context.Background(), later)
		return e
	})
	if err != nil || count != 0 {
		t.Fatal("late completion duplicated", count, err)
	}
}
