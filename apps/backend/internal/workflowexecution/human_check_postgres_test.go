package workflowexecution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestHumanCheckPostgresClosure(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	schema := "workflow_documents_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE work_items(id uuid PRIMARY KEY,status text DEFAULT 'pending'); CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version int,graph jsonb); CREATE TABLE requirement_nodes(id uuid,default_task_rules jsonb);
 CREATE TABLE local_conversations(id uuid PRIMARY KEY,workflow_step_id uuid,work_item_id uuid);
 CREATE TABLE local_conversation_runs(id uuid PRIMARY KEY,conversation_id uuid,status text,final_text text,workflow_projection_status text,workflow_projection_error text,workflow_input_revision bigint,workflow_request_sequence bigint,workflow_projection_retry_at timestamptz,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now());`).Error)
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261019_workflow_documents.sql", "20261019_workflow_documents.sql", "20261023_workflow_restart_latest.sql", "20261027_workflow_document_repair.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}

	user, task, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","name":"最早文档","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN"}]},{"id":"b","name":"第二步","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN"}]},{"id":"h","name":"人工检查","type":"human-check","checkInstruction":"审查文件，并且上传","reviewer":"CURRENT_OWNER","outputType":"TEXT"}],"edges":[{"source":"a","target":"b"},{"source":"b","target":"h"}]}`)
	must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
	must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, pub).Error)
	rt := Runtime{DB: db, ActorID: user, TaskID: task, Publication: Publication{ID: pub, Graph: graph}, ReadValues: func() (Values, error) { return Values{"title": "需求"}, nil }}
	transact := func(fn func(*Runtime) error) error {
		return db.Transaction(func(tx *gorm.DB) error {
			r := rt
			r.DB = tx
			r.CompleteTask = func() error { return tx.Table("work_items").Where("id=?", task).Update("status", "completed").Error }
			return fn(&r)
		})
	}
	must(transact(func(r *Runtime) error { _, e := r.Create(uuid.NewString()); return e }))
	instance, e := rt.Latest()
	must(e)
	add := func(step Step, seq int) {
		conv, run := uuid.NewString(), uuid.NewString()
		must(db.Exec("INSERT INTO local_conversations VALUES (?,?,?)", conv, step.ID, task).Error)
		text := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"doc","type":"MARKDOWN","title":"文档","content":"正文"}]}`, instance.ID, step.ID) + "\n```"
		must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,'completed',?,'PENDING',1,?)", run, conv, text, seq).Error)
		must(seedHistoricalDocumentReplies(context.Background(), db))
	}
	for index, step := range instance.Steps[:2] {
		must(transact(func(r *Runtime) error { _, e := r.Init(instance.ID, step.ID, 1); return e }))
		add(step, 1)
		var out Output
		must(db.Where("step_id=?", step.ID).First(&out).Error)
		must(transact(func(r *Runtime) error {
			_, e := r.ConfirmDocuments(instance.ID, step.ID, ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: int64(index + 1), ExpectedStepVersion: int64(2 + index), ExpectedInputRevision: 1, MaterialVersions: map[string]int64{out.ID: out.MaterialVersion}})
			return e
		}))
	}
	h := instance.Steps[2]
	must(transact(func(r *Runtime) error { _, e := r.Init(instance.ID, h.ID, 1); return e }))
	must(transact(func(r *Runtime) error { _, e := r.Init(instance.ID, h.ID, 1); return e }))
	documents, e := rt.ReviewDocuments(instance.ID, h.ID)
	must(e)
	if len(documents) != 2 || documents[0].SourceStepID != instance.Steps[0].ID || !documents[0].Confirmed {
		t.Fatal("missing all-step unselected documents", documents)
	}
	selection := ReviewSelectionRequest{ExpectedInputRevision: 1, ExpectedStepVersion: 3, Materials: []MaterialRef{documents[0].MaterialRef}}
	must(transact(func(r *Runtime) error { _, e := r.SelectReviewDocuments(instance.ID, h.ID, selection); return e }))
	if e := transact(func(r *Runtime) error { _, e := r.SelectReviewDocuments(instance.ID, h.ID, selection); return e }); e == nil {
		t.Fatal("stale selection accepted")
	}
	selection.ExpectedStepVersion = 4
	selection.Materials = []MaterialRef{{OutputRecordID: uuid.NewString(), MaterialID: uuid.NewString(), ContentVersion: "fake"}}
	if e := transact(func(r *Runtime) error { _, e := r.SelectReviewDocuments(instance.ID, h.ID, selection); return e }); e == nil {
		t.Fatal("foreign material accepted")
	}
	content, e := rt.DocumentContent(instance.ID, h.ID, documents[1].MaterialRef)
	must(e)
	if content != "正文" {
		t.Fatal("unselected preview failed")
	}
	add(instance.Steps[0], 2) // late output appears, but never replaces current selections
	documents, e = rt.ReviewDocuments(instance.ID, h.ID)
	must(e)
	if len(documents) != 3 || documents[1].Confirmed || !documents[0].Selected {
		t.Fatal("late result changed selected/confirmed fact", documents)
	}
	req := ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 3, ExpectedStepVersion: 4, ExpectedInputRevision: 1}
	// Real completion must roll back step/instance/receipt if the task writer fails.
	err = transact(func(r *Runtime) error {
		r.CompleteTask = func() error { return errors.New("writer unavailable") }
		_, e := r.ConfirmDocuments(instance.ID, h.ID, req)
		return e
	})
	if err == nil {
		t.Fatal("completion failure ignored")
	}
	var receipt Values
	must(transact(func(r *Runtime) error { var e error; receipt, e = r.ConfirmDocuments(instance.ID, h.ID, req); return e }))
	if receipt["taskStatus"] != "completed" {
		t.Fatal(receipt)
	}
	must(transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(instance.ID, h.ID, req); return e }))
	var count int64
	must(db.Model(&Confirmation{}).Where("step_id=?", h.ID).Count(&count).Error)
	if count != 1 {
		t.Fatal("duplicate confirmation")
	}
	var status string
	must(db.Table("work_items").Where("id=?", task).Pluck("status", &status).Error)
	if status != "completed" {
		t.Fatal("task was not completed without upload")
	}
	t.Run("consecutive checks advance by position", func(t *testing.T) {
		task, pub := uuid.NewString(), uuid.NewString()
		graph := json.RawMessage(`{"nodes":[{"id":"first","type":"human-check"},{"id":"middle","type":"human-check"},{"id":"last","type":"human-check"}],"edges":[{"source":"first","target":"middle"},{"source":"middle","target":"last"}]}`)
		must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
		must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, pub).Error)
		rt := Runtime{DB: db, ActorID: user, TaskID: task, Publication: Publication{ID: pub, Graph: graph}}
		completed := 0
		transact := func(fn func(*Runtime) error) error {
			return db.Transaction(func(tx *gorm.DB) error {
				r := rt
				r.DB = tx
				r.CompleteTask = func() error {
					completed++
					return tx.Table("work_items").Where("id=?", task).Update("status", "completed").Error
				}
				return fn(&r)
			})
		}
		must(transact(func(r *Runtime) error { _, err := r.Create(uuid.NewString()); return err }))
		for index := 0; index < 3; index++ {
			instance, err := rt.Latest()
			must(err)
			step := instance.Steps[index]
			if instance.CurrentStepID == nil || *instance.CurrentStepID != step.ID || step.Status != "READY" {
				t.Fatalf("step %d not ready: %+v", index, instance)
			}
			must(transact(func(r *Runtime) error { _, err := r.Init(instance.ID, step.ID, step.InputRevision); return err }))
			instance, err = rt.Latest()
			must(err)
			step = instance.Steps[index]
			req := ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: instance.StateVersion, ExpectedStepVersion: step.StateVersion, ExpectedInputRevision: step.InputRevision}
			for attempt := 0; attempt < 2; attempt++ {
				must(transact(func(r *Runtime) error { _, err := r.ConfirmDocuments(instance.ID, step.ID, req); return err }))
			}
			var count int64
			must(db.Model(&Confirmation{}).Where("step_id=?", step.ID).Count(&count).Error)
			if count != 1 {
				t.Fatalf("duplicate receipt: %d", count)
			}
			var status string
			must(db.Table("work_items").Where("id=?", task).Pluck("status", &status).Error)
			if index < 2 && (status == "completed" || completed != 0) {
				t.Fatal("intermediate check completed task")
			}
			if index == 2 && (status != "completed" || completed != 1) {
				t.Fatal("final check did not complete exactly once")
			}
		}
	})

}
