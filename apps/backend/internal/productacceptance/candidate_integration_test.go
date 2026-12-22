package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func testCandidateCaptureAndReopen(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	schema := `CREATE TABLE requirements(id uuid PRIMARY KEY,requirement_no text,title text,requirement_type text DEFAULT 'PRODUCT',project_id uuid,lead_business_id uuid,info_review_complexity text,deleted_at timestamptz,updated_at timestamptz DEFAULT now(),template_name_snapshot text DEFAULT '常规需求');
 CREATE TABLE projects(id uuid PRIMARY KEY,space_id uuid,deleted_at timestamptz);
 CREATE TABLE spaces(id uuid PRIMARY KEY,status text NOT NULL DEFAULT 'ACTIVE',deleted_at timestamptz);
 CREATE TABLE space_business(space_id uuid,business_id uuid,deleted_at timestamptz);
 CREATE TABLE business(id uuid PRIMARY KEY,parent_id uuid,deleted_at timestamptz,status text NOT NULL DEFAULT 'ACTIVE',name text DEFAULT '');
 CREATE TABLE IF NOT EXISTS users(id uuid PRIMARY KEY,status text,deleted_at timestamptz);
 CREATE TABLE resource_pool_profiles(user_id uuid PRIMARY KEY,in_sync_scope boolean,employment_status text);
 CREATE TABLE roles(id uuid PRIMARY KEY,role_key text,status text,deleted_at timestamptz);
 CREATE TABLE requirement_participants(id uuid PRIMARY KEY,requirement_id uuid,user_id uuid,role_id uuid,is_primary boolean,member_type text,deleted_at timestamptz);
 CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,title text,deleted_at timestamptz);
 CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,requirement_node_id text,assignee_user_id text,title text,work_item_type text,status text,completed_at timestamptz,deleted_at timestamptz);
 CREATE TABLE work_item_acceptance_reports(id uuid PRIMARY KEY,work_item_id uuid UNIQUE,requirement_id uuid,environment text,content jsonb,version bigint,submission_count integer,last_submitted_at timestamptz,last_submitted_content jsonb,last_submitted_by uuid,updated_at timestamptz);
 CREATE TABLE work_item_acceptance_report_bugs(report_id uuid,bug_id uuid,sort_order integer);
 CREATE TABLE requirement_business_line(requirement_id uuid,business_id uuid,business_type text,deleted_at timestamptz);`
	if err := db.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/20261102_product_acceptance_review.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	req, space, business, pd, role, node, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	project := uuid.NewString()
	submitted := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	completed := submitted.Add(time.Hour)
	observed := completed.Add(time.Minute)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO projects(id,space_id) VALUES (?,?)`, []any{project, space}},
		{`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity,updated_at) VALUES (?,'REQ-1','source',?,?,'L2',?)`, []any{req, project, business, submitted}},
		{`INSERT INTO business(id) VALUES (?)`, []any{business}},
		{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{pd}},
		{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{pd}},
		{`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, []any{role}},
		{`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, []any{node}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{a, b} {
		title := "custom PD acceptance"
		if i == 1 {
			title = "custom PD task"
		}
		if err := db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?, ?,?,'task','completed',?)`, id, req, node, pd, title, completed).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"text":"original"}',1,1,?,'{"text":"original"}',?,?)`, uuid.NewString(), id, req, submitted, pd, submitted).Error; err != nil {
			t.Fatal(err)
		}
	}
	bug := uuid.NewString()
	if err := db.Exec(`INSERT INTO work_item_acceptance_report_bugs(report_id,bug_id,sort_order) SELECT id,?,1 FROM work_item_acceptance_reports WHERE work_item_id=?`, bug, a).Error; err != nil {
		t.Fatal(err)
	}
	// A PD participant is explicit, but not initially primary.
	participant := uuid.NewString()
	if err := db.Exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,false,'PARTICIPANT')`, participant, req, pd, role).Error; err != nil {
		t.Fatal(err)
	}
	seedRequirementScope(t, db, req)
	opts := SourceOptions{Schedule: "17:00"}
	if err := db.Exec(`UPDATE work_items SET status='in_progress',completed_at=NULL WHERE id=?`, b).Error; err != nil {
		t.Fatal(err)
	}
	partial, err := store.RefreshRequirement(ctx, req, completed.Add(10*time.Second), opts)
	if err != nil || partial.State != "paused" {
		t.Fatalf("partial PD completion entered pool %+v %v", partial, err)
	}
	var partialCount int64
	db.Table("product_acceptance_snapshots").Where("requirement_id=?", req).Count(&partialCount)
	if partialCount != 1 {
		t.Fatalf("completed task evidence not frozen independently: %d", partialCount)
	}
	if err := db.Exec(`UPDATE work_item_acceptance_reports SET content='{"text":"post-completion draft"}',version=2,updated_at=? WHERE work_item_id=?`, completed.Add(15*time.Second), a).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE work_items SET status='completed',completed_at=? WHERE id=?`, completed.Add(20*time.Second), b).Error; err != nil {
		t.Fatal(err)
	}
	facts, err := store.RefreshRequirement(ctx, req, observed, opts)
	if err != nil || facts.State != "quarantined" || facts.Reason != "primary_pd_missing" {
		t.Fatalf("primary inferred from report/task: %+v %v", facts, err)
	}
	if err := db.Exec(`UPDATE requirement_participants SET is_primary=true WHERE id=?`, participant).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, observed.Add(time.Minute), opts)
	if err != nil || facts.State != "eligible" || len(facts.SnapshotIDs) != 2 {
		t.Fatalf("candidate %+v %v", facts, err)
	}
	version := facts.Revision
	snapshots := append([]string(nil), facts.SnapshotIDs...)
	if err := db.Exec(`UPDATE work_item_acceptance_reports SET content='{"text":"draft changed"}',version=2,updated_at=?`, observed).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, observed.Add(2*time.Minute), opts)
	if err != nil || facts.Revision != version {
		t.Fatalf("mutable draft changed frozen facts %+v %v", facts, err)
	}
	var stored struct{ Content json.RawMessage }
	if err := db.Raw(`SELECT content FROM product_acceptance_snapshots WHERE id=?`, snapshots[0]).Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	var frozen struct {
		Report map[string]any `json:"report"`
	}
	if err := json.Unmarshal(stored.Content, &frozen); err != nil {
		t.Fatal(err)
	}
	if frozen.Report["text"] != "original" {
		t.Fatalf("completion snapshot changed: %s", stored.Content)
	}
	// A later submitted report (not just a draft) must not replace any of
	// the completed tasks' evidence, metadata or frozen bug list.
	frozenRows := func(conn *gorm.DB) string {
		t.Helper()
		var body string
		if err := conn.Raw(`SELECT jsonb_agg(to_jsonb(s) ORDER BY id)::text FROM product_acceptance_snapshots s WHERE requirement_id=?`, req).Row().Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	beforeResubmission := frozenRows(db)
	var evidence []struct {
		WorkItemID, SubmittedBy  string
		ReportVersion            int64
		SubmittedAt, CompletedAt time.Time
		Content                  json.RawMessage
	}
	if err := db.Table("product_acceptance_snapshots").Where("requirement_id=?", req).Find(&evidence).Error; err != nil || len(evidence) != 2 {
		t.Fatal("missing completed task snapshots", evidence, err)
	}
	for _, row := range evidence {
		var payload struct {
			Report map[string]any `json:"report"`
			BugIDs []string       `json:"bugIds"`
		}
		if err := json.Unmarshal(row.Content, &payload); err != nil {
			t.Fatal(err)
		}
		wantCompleted := completed
		wantBugs := 0
		if row.WorkItemID == a {
			wantBugs = 1
		} else if row.WorkItemID == b {
			wantCompleted = completed.Add(20 * time.Second)
		} else {
			t.Fatal("unexpected frozen work item", row)
		}
		if row.ReportVersion != 1 || row.SubmittedBy != pd || !row.SubmittedAt.Equal(submitted) || !row.CompletedAt.Equal(wantCompleted) || payload.Report["text"] != "original" || len(payload.BugIDs) != wantBugs || (wantBugs == 1 && payload.BugIDs[0] != bug) {
			t.Fatal("incomplete frozen evidence", row, payload)
		}
	}
	// Roll back this later-time fixture before the existing reopen scenario,
	// which intentionally recompletes at its original earlier timestamp.
	postTx := db.Begin()
	if postTx.Error != nil {
		t.Fatal(postTx.Error)
	}
	defer postTx.Rollback()
	if err := postTx.Exec(`UPDATE work_item_acceptance_reports SET content='{"text":"later submitted report"}',version=3,submission_count=2,last_submitted_content='{"text":"later submitted report"}',last_submitted_at=?,updated_at=? WHERE work_item_id IN (?,?)`, observed.Add(2*time.Minute), observed.Add(2*time.Minute), a, b).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = NewStore(postTx).RefreshRequirement(ctx, req, observed.Add(150*time.Second), opts)
	if err != nil || facts.Revision != version || frozenRows(postTx) != beforeResubmission {
		t.Fatal("later submission replaced completion evidence", facts, err)
	}
	if err := postTx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE work_items SET status='in_progress',completed_at=NULL WHERE id=?`, b).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, observed.Add(3*time.Minute), opts)
	if err != nil || facts.State != "paused" || facts.Revision != version+1 {
		t.Fatalf("reopen did not suspend %+v %v", facts, err)
	}
	if err := db.Exec(`UPDATE work_items SET status='completed',completed_at=? WHERE id=?`, completed, b).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, observed.Add(4*time.Minute), opts)
	if err != nil || facts.State != "eligible" {
		t.Fatalf("recomplete %+v %v", facts, err)
	}
	frozenRevision := facts.Revision
	if err := store.Transaction(ctx, func(tx *Store) error {
		_, _, err := tx.Claim(ctx, Claim{RequirementID: req, Source: "manual", State: "committed"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE work_items SET status='in_progress',completed_at=NULL WHERE id=?`, a).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, observed.Add(5*time.Minute), opts)
	if err != nil || facts.Revision != frozenRevision {
		t.Fatalf("post-participation mutated frozen candidate %+v %v", facts, err)
	}
	t.Run("historical_recovery", func(t *testing.T) { testHistoricalCandidateRecovery(t, db, pd, role, business, node, project) })
	// Both schema generations exist in repository fixtures. UUID relations
	// must work without a text=uuid operator error, and identity case must not
	// change candidate history or bypass the per-requirement lock.
	if err := db.Exec(`DROP INDEX IF EXISTS idx_product_acceptance_source_requirement`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`ALTER TABLE work_items ALTER COLUMN requirement_id TYPE uuid USING requirement_id::uuid, ALTER COLUMN requirement_node_id TYPE uuid USING requirement_node_id::uuid, ALTER COLUMN assignee_user_id TYPE uuid USING assignee_user_id::uuid`).Error; err != nil {
		t.Fatal(err)
	}
	var historical struct{ ID string }
	if err := db.Raw(`SELECT id FROM requirements WHERE requirement_no='REQ-HIST'`).Scan(&historical).Error; err != nil {
		t.Fatal(err)
	}
	original, err := store.previousCandidate(ctx, historical.ID)
	if err != nil {
		t.Fatal(err)
	}
	typed, err := store.RefreshRequirement(ctx, strings.ToUpper(historical.ID), time.Date(2026, 11, 6, 11, 0, 0, 0, time.UTC), SourceOptions{Schedule: "17:00", ReadBusinessFromNewTable: true})
	if err != nil || typed.Revision != original.Revision {
		t.Fatalf("UUID schema or identity changed candidate %+v %v", typed, err)
	}
	var unchanged time.Time
	if err := db.Raw(`SELECT updated_at FROM requirements WHERE id=?`, req).Scan(&unchanged).Error; err != nil || !unchanged.Equal(submitted) {
		t.Fatalf("blind collection touched public requirement %v %v", unchanged, err)
	}
}

func testHistoricalCandidateRecovery(t *testing.T, db *gorm.DB, pd, role, business, node, project string) {
	ctx := context.Background()
	store := NewStore(db)
	req, task := uuid.NewString(), uuid.NewString()
	submitted := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	completed := submitted.Add(time.Hour)
	if err := db.Exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-HIST','historical',?,?,'L2')`, req, project, business).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, uuid.NewString(), req, pd, role).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','task','completed',?)`, task, req, node, pd, completed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"draft":"changed"}',2,1,?,'{"draft":"original"}',?,?)`, uuid.NewString(), task, req, submitted, pd, completed.Add(time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	before := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	seedRequirementScope(t, db, req)
	opts := SourceOptions{Schedule: "17:00"}
	facts, err := store.RefreshRequirement(ctx, req, before, opts)
	if err != nil || facts.State != "eligible" {
		t.Fatalf("pool-time report was not archived %+v %v", facts, err)
	}
	// New genuine PD completion provides new evidence; old report history is
	// neither backdated nor fabricated to fill the missed Friday batch.
	resubmitted := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	recompleted := resubmitted.Add(time.Minute)
	if err := db.Exec(`UPDATE work_item_acceptance_reports SET content='{"new":"submission"}',version=3,submission_count=2,last_submitted_at=?,last_submitted_content='{"new":"submission"}',updated_at=? WHERE work_item_id=?`, resubmitted, resubmitted, task).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE work_items SET completed_at=? WHERE id=?`, recompleted, task).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, recompleted.Add(time.Minute), opts)
	if err != nil || facts.State != "eligible" || facts.EligibleFromRunDate != "2026-11-13" {
		t.Fatalf("repaired candidate backfilled frozen batch %+v %v", facts, err)
	}
	// The configured business read path is authoritative; missing new-table
	// mapping must not silently fall back to the legacy requirement column.
	opts.ReadBusinessFromNewTable = true
	facts, err = store.RefreshRequirement(ctx, req, recompleted.Add(2*time.Minute), opts)
	if err != nil || facts.State != "quarantined" || facts.Reason != "business_missing" {
		t.Fatalf("business read path ignored %+v %v", facts, err)
	}
	other := uuid.NewString()
	if err := db.Exec(`INSERT INTO business(id) VALUES (?)`, other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO requirement_business_line(requirement_id,business_id,business_type) VALUES (?,?,'LEAD')`, req, other).Error; err != nil {
		t.Fatal(err)
	}
	seedRequirementScope(t, db, req, other)
	facts, err = store.RefreshRequirement(ctx, req, recompleted.Add(3*time.Minute), opts)
	if err != nil || facts.State != "eligible" || facts.BusinessID != other {
		t.Fatalf("typed business source %+v %v", facts, err)
	}
	if err := db.Exec(`UPDATE projects SET deleted_at=now() WHERE id=?`, project).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, recompleted.Add(4*time.Minute), opts)
	if err != nil || facts.State != "quarantined" || facts.Reason != "workspace_missing" {
		t.Fatalf("invalid project workspace entered denominator %+v %v", facts, err)
	}
	if err := db.Exec(`UPDATE projects SET deleted_at=NULL WHERE id=?`, project).Error; err != nil {
		t.Fatal(err)
	}
	facts, err = store.RefreshRequirement(ctx, req, recompleted.Add(5*time.Minute), opts)
	if err != nil || facts.State != "eligible" {
		t.Fatalf("workspace recovery %+v %v", facts, err)
	}
	revision := facts.Revision
	failure := errors.New("source transaction failed")
	nextCompletion := recompleted.Add(time.Hour)
	err = store.Transaction(ctx, func(tx *Store) error {
		if err := tx.DB().Exec(`UPDATE work_items SET completed_at=? WHERE id=?`, nextCompletion, task).Error; err != nil {
			return err
		}
		if _, err := tx.RefreshRequirement(ctx, req, nextCompletion.Add(time.Minute), opts); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var current struct{ CompletedAt time.Time }
	if err := db.Raw(`SELECT completed_at FROM work_items WHERE id=?`, task).Scan(&current).Error; err != nil || !current.CompletedAt.Equal(recompleted) {
		t.Fatalf("source escaped rollback %+v %v", current, err)
	}
	var count int64
	db.Table("product_acceptance_snapshots").Where("work_item_id=? AND completed_at=?", task, nextCompletion).Count(&count)
	if count != 0 {
		t.Fatal("snapshot escaped rollback")
	}
	latest, err := store.previousCandidate(ctx, req)
	if err != nil || latest.Revision != revision {
		t.Fatalf("candidate escaped rollback %+v %v", latest, err)
	}
}
