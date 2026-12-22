// @file internal/workflowexecution/runtime_postgres_test.go
// @module workflowexecution
// @description PostgreSQL lifecycle, confirmation and task reopening integration coverage.
// @owner Snow-Web3-BE, beckham-be
package workflowexecution

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

// Runs only against an explicitly configured test DB, in its own schema.
func TestManualFormPostgresClosure(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	schema := "workflow_test_" + uuid.NewString()[:8]
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE work_items(id uuid PRIMARY KEY,status text NOT NULL DEFAULT 'pending'); CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version integer,graph jsonb); CREATE TABLE business(id uuid PRIMARY KEY,title text,priority text); CREATE TABLE requirement_nodes(id uuid PRIMARY KEY, default_task_rules jsonb);`).Error)
	migration, err := os.ReadFile("../../sql/migrations/20261016_workflow_manual_execution.sql")
	must(err)
	must(db.Exec(string(migration)).Error)
	docsMigration, docErr := os.ReadFile("../../sql/migrations/20261019_workflow_documents.sql")
	must(docErr)
	must(db.Exec(string(docsMigration)).Error)
	must(db.Exec(string(migration)).Error)
	// Include the production cancellation trigger: it must not block explicit node reprocessing.
	must(db.Exec("ALTER TABLE work_items ADD COLUMN deleted_at timestamptz").Error)
	cancellationMigration, e := os.ReadFile("../../sql/migrations/20261016_workflow_task_cancellation.sql")
	must(e)
	must(db.Exec(string(cancellationMigration)).Error)
	reprocessMigration, e := os.ReadFile("../../sql/migrations/20261021_workflow_reprocess.sql")
	must(e)
	must(db.Exec(string(reprocessMigration)).Error)
	restartMigration, e := os.ReadFile("../../sql/migrations/20261023_workflow_restart_latest.sql")
	must(e)
	must(db.Exec(string(restartMigration)).Error)
	task, user, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"}]}},{"id":"b","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"priority"}]}}],"edges":[{"source":"a","target":"b"}]}`)
	must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
	must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, pub).Error)
	must(db.Exec("INSERT INTO business VALUES (?,'原始标题','P1')", task).Error)
	if err := db.Exec("UPDATE work_items SET status='completed' WHERE id=?", task).Error; err == nil {
		t.Fatal("task completed outside workflow")
	}
	rt := Runtime{DB: db, TaskID: task, ActorID: user, Publication: Publication{ID: pub, Version: 1, Graph: graph}}
	failWrite := false
	failComplete := false
	run := func(fn func(*Runtime) error) error {
		return db.Transaction(func(tx *gorm.DB) error {
			r := rt
			r.DB = tx
			r.ReadValues = func() (Values, error) {
				var row struct{ Title, Priority string }
				e := tx.Raw("SELECT title,priority FROM business WHERE id=? FOR UPDATE", task).Scan(&row).Error
				return Values{"title": row.Title, "priority": row.Priority}, e
			}
			r.WriteValues = func(v Values) error {
				if failWrite {
					return errors.New("domain failed")
				}
				return tx.Table("business").Where("id=?", task).Updates(map[string]any(v)).Error
			}
			r.CompleteTask = func() error {
				if failComplete {
					return errors.New("completion failed")
				}
				return tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", task).Error
			}
			r.ReopenTask = func() error { return tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error }
			return fn(&r)
		})
	}
	var receipt Values
	key := uuid.NewString()
	must(run(func(r *Runtime) error { var e error; receipt, e = r.Create(key); return e }))
	instanceID := receipt["instanceId"].(string)
	originalReceipt := Hash(receipt)
	instance, err := rt.Latest()
	must(err)
	first, second := instance.Steps[0], instance.Steps[1]
	if err = run(func(r *Runtime) error { _, e := r.Init(instanceID, second.ID, 1); return e }); err == nil {
		t.Fatal("locked step allowed")
	}
	must(run(func(r *Runtime) error { _, e := r.Init(instanceID, first.ID, 1); return e }))
	// Required fields still block confirmation when no AI run exists.
	err = run(func(r *Runtime) error {
		if e := r.DB.Model(&Output{}).Where("step_id=?", first.ID).Update("draft_values", `{"title":""}`).Error; e != nil {
			return e
		}
		_, e := r.Confirm(instanceID, first.ID, ConfirmRequest{uuid.NewString(), 1, 2, 1, 1})
		return e
	})
	var invalid *Error
	if !errors.As(err, &invalid) || invalid.Code != "FORM_INVALID" {
		t.Fatalf("required field accepted without AI: %v", err)
	}

	must(run(func(r *Runtime) error {
		_, e := r.Patch(instanceID, first.ID, PatchRequest{1, 1, []Change{{Op: "SET", Key: "title", Value: "新标题"}}})
		return e
	}))
	var title string
	must(db.Raw("SELECT title FROM business WHERE id=?", task).Scan(&title).Error)
	if title != "原始标题" {
		t.Fatal("draft wrote business")
	}
	req := ConfirmRequest{uuid.NewString(), 1, 2, 1, 2}
	failWrite = true
	if err = run(func(r *Runtime) error { _, e := r.SaveForm(instanceID, first.ID, SaveFormRequest{1, 2}); return e }); err == nil {
		t.Fatal("failure ignored")
	}
	failWrite = false
	instance, err = rt.Latest()
	must(err)
	if instance.Steps[0].Status != "READY" {
		t.Fatal("failure advanced")
	}
	must(db.Exec("UPDATE business SET title='他人修改' WHERE id=?", task).Error)
	if err = run(func(r *Runtime) error { _, e := r.SaveForm(instanceID, first.ID, SaveFormRequest{1, 2}); return e }); err == nil {
		t.Fatal("business conflict ignored")
	}
	must(db.Exec("UPDATE business SET title='原始标题' WHERE id=?", task).Error)
	must(run(func(r *Runtime) error { _, e := r.SaveForm(instanceID, first.ID, SaveFormRequest{1, 2}); return e }))
	req.DraftVersion = 3
	// Saved required values can confirm without an AI run.
	var confirmed Values
	must(run(func(r *Runtime) error { var e error; confirmed, e = r.Confirm(instanceID, first.ID, req); return e }))
	must(db.Raw("SELECT title FROM business WHERE id=?", task).Scan(&title).Error)
	if title != "新标题" {
		t.Fatal(title)
	}
	must(run(func(r *Runtime) error {
		v, e := r.Confirm(instanceID, first.ID, req)
		if e == nil && Hash(v) != Hash(confirmed) {
			return errors.New("receipt changed")
		}
		return e
	}))
	changed := req
	changed.DraftVersion++
	if err = run(func(r *Runtime) error { _, e := r.Confirm(instanceID, first.ID, changed); return e }); err == nil {
		t.Fatal("idempotency conflict ignored")
	}
	must(run(func(r *Runtime) error {
		v, e := r.Create(key)
		if e == nil && Hash(v) != originalReceipt {
			return errors.New("creation receipt changed")
		}
		return e
	}))
	must(run(func(r *Runtime) error { _, e := r.Init(instanceID, second.ID, 1); return e }))
	must(db.Exec("UPDATE business SET priority='P2' WHERE id=?", task).Error)
	if err = run(func(r *Runtime) error {
		_, e := r.Confirm(instanceID, second.ID, ConfirmRequest{uuid.NewString(), 2, 3, 1, 1})
		return e
	}); err == nil {
		t.Fatal("unchanged draft confirmed stale business value")
	}
	must(db.Exec("UPDATE business SET priority='P1' WHERE id=?", task).Error)
	failComplete = true
	if err = run(func(r *Runtime) error {
		_, e := r.Confirm(instanceID, second.ID, ConfirmRequest{uuid.NewString(), 2, 3, 1, 1})
		return e
	}); err == nil {
		t.Fatal("completion failure ignored")
	}
	instance, err = rt.Latest()
	must(err)
	if instance.Status != "ACTIVE" || instance.Steps[1].Status != "READY" {
		t.Fatal("partial confirmation was not rolled back")
	}
	failComplete = false
	must(run(func(r *Runtime) error {
		_, e := r.Confirm(instanceID, second.ID, ConfirmRequest{uuid.NewString(), 2, 3, 1, 1})
		return e
	}))
	var status string
	must(db.Raw("SELECT status FROM work_items WHERE id=?", task).Scan(&status).Error)
	if status != "completed" {
		t.Fatal(status)
	}
	var count int64
	must(db.Model(&Confirmation{}).Count(&count).Error)
	if count != 2 {
		t.Fatal(count)
	}
	if err = db.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error; err == nil {
		t.Fatal("completed task reopened without reprocessing a node")
	}
	instance, err = rt.Latest()
	must(err)
	must(run(func(r *Runtime) error {
		_, e := r.Reprocess(instanceID, first.ID, ReprocessRequest{instance.StateVersion, instance.Steps[0].StateVersion})
		return e
	}))
	instance, err = rt.Latest()
	must(err)
	if instance.Status != "ACTIVE" || instance.Steps[1].Status != "CONFIRMED" {
		t.Fatal("default reprocess changed successor", instance)
	}
	must(db.Raw("SELECT status FROM work_items WHERE id=?", task).Scan(&status).Error)
	if status != "in_progress" {
		t.Fatal(status)
	}
	must(run(func(r *Runtime) error {
		_, e := r.Confirm(instanceID, first.ID, ConfirmRequest{uuid.NewString(), instance.StateVersion, instance.Steps[0].StateVersion, 1, 3})
		return e
	}))
	instance, err = rt.Latest()
	must(err)
	if instance.Status != "COMPLETED" {
		t.Fatal("unaffected final node required another confirmation")
	}
	for _, q := range []string{"DELETE FROM workflow_publications WHERE id=?", "UPDATE workflow_publications SET graph='{}' WHERE id=?"} {
		if err = db.Exec(q, pub).Error; err == nil {
			t.Fatal("publication not protected")
		}
	}
	if err = db.Exec("UPDATE work_items SET workflow_publication_id=NULL WHERE id=?", task).Error; err == nil {
		t.Fatal("task binding not protected")
	}
	for _, terminalStatus := range []string{"cancelled", "skipped"} {
		closedTask := uuid.NewString()
		must(db.Exec("INSERT INTO work_items(id,workflow_publication_id,status) VALUES (?,?,?)", closedTask, pub, terminalStatus).Error)
		if err = db.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", closedTask).Error; err == nil {
			t.Fatal("cancelled/skipped task reopened", terminalStatus)
		}
	}
	deletedTask := uuid.NewString()
	must(db.Exec("INSERT INTO work_items(id,workflow_publication_id,deleted_at) VALUES (?,?,now())", deletedTask, pub).Error)
	if err = db.Exec("UPDATE work_items SET deleted_at=NULL WHERE id=?", deletedTask).Error; err == nil {
		t.Fatal("deleted workflow task restored")
	}
}

func TestWorkflowRulePublicationProtection(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	schema := "workflow_rules_" + uuid.NewString()[:8]
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE work_items(id uuid PRIMARY KEY,status text); CREATE TABLE workflows(id uuid PRIMARY KEY); CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid REFERENCES workflows(id) ON DELETE CASCADE,version integer,graph jsonb); CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,default_task_rules jsonb);`).Error)
	migration, e := os.ReadFile("../../sql/migrations/20261016_workflow_manual_execution.sql")
	must(e)
	must(db.Exec(string(migration)).Error)
	workflow, pub, node := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO workflows VALUES (?)", workflow).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,'{}')", pub, workflow).Error)
	must(db.Exec(`INSERT INTO requirement_nodes VALUES (?,jsonb_build_array(jsonb_build_object('workflowPublicationId',?::text)))`, node, pub).Error)
	for _, q := range []struct{ sql, id string }{{"DELETE FROM workflow_publications WHERE id=?", pub}, {"DELETE FROM workflows WHERE id=?", workflow}} {
		if db.Exec(q.sql, q.id).Error == nil {
			t.Fatal("rule-only publication reference deleted")
		}
	}
	must(db.Exec("DELETE FROM requirement_nodes WHERE id=?", node).Error)
	must(db.Exec("DELETE FROM workflows WHERE id=?", workflow).Error)
}
