package productacceptance

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSourceTaskSetAndStageQualificationPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated source qualification fixture")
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
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_sources_") {
		t.Fatal("dedicated source fixture required", err)
	}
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
	observed := time.Date(2027, 11, 4, 8, 0, 0, 0, time.UTC)
	store := NewStore(tx)
	store.now = func() time.Time { return observed }
	original, pd := seedManagementCandidate(t, tx, store)
	req := uuid.NewString()
	node := uuid.NewString()
	exec(`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, node)
	exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) SELECT ?,'REQ-SOURCE-SET','source task set',project_id,lead_business_id,info_review_complexity FROM requirements WHERE id=?`, req, original)
	exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) SELECT ?,?,user_id,role_id,true,'PARTICIPANT' FROM requirement_participants WHERE requirement_id=? AND is_primary=true`, uuid.NewString(), req, original)
	refresh := func() *CandidateFacts {
		t.Helper()
		observed = observed.Add(time.Minute)
		facts, err := store.RefreshRequirement(context.Background(), req, observed, SourceOptions{Schedule: "17:00"})
		if err != nil {
			t.Fatal(err)
		}
		return facts
	}
	countSnapshots := func() int64 {
		t.Helper()
		var n int64
		if err := tx.Table("product_acceptance_snapshots").Where("requirement_id=?", req).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	addTask := func(title, status string) string {
		t.Helper()
		id := uuid.NewString()
		exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,?,'task',?,NULL)`, id, req, node, pd, title, status)
		return id
	}
	submit := func(task, environment string) {
		t.Helper()
		exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,?,'{"resultHtml":"submitted"}',1,1,?,'{"resultHtml":"submitted"}',?,?)`, uuid.NewString(), task, req, environment, observed, pd, observed)
	}
	if facts := refresh(); facts == nil || facts.State != "paused" || facts.Reason != "no_test_pd_tasks" || countSnapshots() != 0 {
		t.Fatal("empty test task set qualified", facts)
	}
	first := addTask("PD验收", "in_progress")
	submit(first, "test")
	if facts := refresh(); facts == nil || facts.State != "paused" || countSnapshots() != 0 {
		t.Fatal("report submission alone qualified unfinished task", facts)
	}
	exec(`UPDATE work_items SET status='completed',completed_at=? WHERE id=?`, observed, first)
	facts := refresh()
	if facts == nil || facts.State != "eligible" || len(facts.SourceTaskIDs) != 1 || len(facts.SnapshotIDs) != 1 || facts.ExecutionPDID != pd {
		t.Fatal("completed task did not qualify", facts)
	}
	firstRevision := facts.Revision
	firstObservation := string(facts.CompletionObservation)
	for _, stage := range []struct{ title, environment string }{{"PD预发验收", "pre_release"}, {"PD线上验收", "production"}} {
		task := addTask(stage.title, "completed")
		submit(task, stage.environment)
		exec(`UPDATE work_items SET completed_at=? WHERE id=?`, observed, task)
	}
	facts = refresh()
	if facts.Revision != firstRevision || len(facts.SourceTaskIDs) != 1 || countSnapshots() != 1 {
		t.Fatal("non-test stages changed test qualification", facts)
	}
	facts = refresh()
	if facts.Revision != firstRevision || countSnapshots() != 1 {
		t.Fatal("repeated completion observation created evidence", facts)
	}
	second := addTask("PD验收", "in_progress")
	submit(second, "test")
	facts = refresh()
	if facts.State != "paused" || facts.Revision != firstRevision || string(facts.CompletionObservation) == firstObservation || len(facts.SourceTaskIDs) != 2 || countSnapshots() != 1 {
		t.Fatal("new unfinished test task did not suspend candidate", facts)
	}
	exec(`UPDATE work_items SET status='completed',completed_at=? WHERE id=?`, observed, second)
	facts = refresh()
	if facts.State != "eligible" || len(facts.SnapshotIDs) != 2 || facts.ExecutionPDID != pd {
		t.Fatal("all valid test tasks did not qualify", facts)
	}
	other, participant := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, other)
	exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, other)
	exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) SELECT ?,?, ?,role_id,true,'PARTICIPANT' FROM requirement_participants WHERE requirement_id=? AND is_primary=true LIMIT 1`, participant, req, other, req)
	facts = refresh()
	if facts.State != "quarantined" || facts.Reason != "primary_pd_ambiguous" || facts.ExecutionPDID != "" {
		t.Fatal("ambiguous main PD inferred from task or report", facts)
	}
	exec(`UPDATE requirement_participants SET deleted_at=? WHERE id=?`, observed, participant)
	facts = refresh()
	if facts.State != "eligible" || facts.ExecutionPDID != pd || len(facts.SnapshotIDs) != 2 {
		t.Fatal("main PD repair did not restore qualification", facts)
	}
}
