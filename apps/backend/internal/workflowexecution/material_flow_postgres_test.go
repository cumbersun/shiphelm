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

func TestMaterialFlowPostgres(t *testing.T) {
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
	graph := json.RawMessage(`{"nodes":[{"id":"a","name":"最早文档","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN","usage":"REFERENCE"}]},{"id":"b","name":"第二步","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN"}]},{"id":"h","name":"人工检查","type":"human-check","checkInstruction":"审查文件，并且上传","reviewer":"CURRENT_OWNER","outputType":"TEXT"}],"edges":[{"source":"a","target":"b"},{"source":"b","target":"h"}]}`)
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

	a, b, h := instance.Steps[0], instance.Steps[1], instance.Steps[2]
	confirm := func(step Step) {
		t.Helper()
		var current Step
		must(db.First(&current, "id=?", step.ID).Error)
		var inst Instance
		must(db.First(&inst, "id=?", instance.ID).Error)
		var outputs []Output
		must(db.Where("step_id=?", step.ID).Find(&outputs).Error)
		versions := map[string]int64{}
		for _, o := range outputs {
			versions[o.ID] = o.MaterialVersion
		}
		must(transact(func(r *Runtime) error {
			_, e := r.ConfirmDocuments(instance.ID, step.ID, ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInputRevision: 1, ExpectedStepVersion: current.StateVersion, ExpectedInstanceVersion: inst.StateVersion, MaterialVersions: versions})
			return e
		}))
	}
	must(transact(func(r *Runtime) error { _, e := r.Init(instance.ID, a.ID, 1); return e }))
	add(a, 1)
	var out Output
	must(db.Where("step_id=?", a.ID).First(&out).Error)
	// Exclusion persists; restoring does not depend on the old Selected default.
	for _, selected := range []bool{false, true} {
		must(transact(func(r *Runtime) error {
			_, e := r.SelectDocument(instance.ID, a.ID, SelectDocumentRequest{ExpectedInputRevision: 1, ExpectedMaterialVersion: out.MaterialVersion, OutputRecordID: out.ID, MaterialID: out.Materials[0].MaterialID, Selected: selected})
			return e
		}))
		must(db.First(&out, "id=?", out.ID).Error)
		if out.Materials[0].ExcludedFromNext == selected {
			t.Fatal("exclusion not persisted")
		}
	}
	confirm(a)
	must(transact(func(r *Runtime) error { _, e := r.Init(instance.ID, b.ID, 1); return e }))
	detail, e := rt.Detail(instance.ID, b.ID)
	must(e)
	if len(detail["upstreamDocuments"].([]DocumentMaterial)) != 1 {
		t.Fatal("previous output not attached")
	}
	add(b, 1)
	confirm(b)
	must(transact(func(r *Runtime) error { _, e := r.Init(instance.ID, h.ID, 1); return e }))
	detail, e = rt.Detail(instance.ID, h.ID)
	must(e)
	review := detail["reviewDocuments"].([]ReviewDocument)
	if len(review) != 1 || review[0].SourceStepID != b.ID {
		t.Fatal("reference leaked into final", review)
	}
	// Revoke rolls back both the published-copy deletion and the association on failure.
	var final Output
	must(db.Where("step_id=?", b.ID).First(&final).Error)
	artifact := uuid.NewString()
	association, gateway := uuid.NewString(), uuid.NewString()
	must(db.Exec("CREATE TABLE local_gateway_devices(id uuid PRIMARY KEY); INSERT INTO local_gateway_devices VALUES (?)", gateway).Error)
	associationSchema, e := os.ReadFile("../../sql/migrations/add_local_conversation_artifacts.sql")
	must(e)
	must(db.Exec(string(associationSchema)).Error)
	deletedSchema, e := os.ReadFile("../../sql/migrations/add_local_artifact_deleted_at.sql")
	must(e)
	must(db.Exec(string(deletedSchema)).Error)
	must(db.Exec(`INSERT INTO local_conversation_artifacts(id,user_id,work_item_id,requirement_id,gateway_id,file_path,path_hash,status,last_published_artifact_id,published_at) VALUES (?,?,?,?,?,'/tmp/deliverable.md',?,'published',?,now())`, association, user, task, uuid.NewString(), gateway, fmt.Sprintf("%064d", 1), artifact).Error)
	final.Materials[0].ArtifactID = association
	final.Materials[0].PublishedArtifactID = artifact
	must(db.Save(&final).Error)
	must(db.Exec("CREATE TABLE published_copy(id text PRIMARY KEY);INSERT INTO published_copy VALUES (?)", artifact).Error)
	req := RevokePublicationRequest{MaterialRef: final.Materials[0].MaterialRef, ArtifactID: artifact}
	err = transact(func(r *Runtime) error {
		r.DeletePublishedArtifact = func(id string) error {
			if e := r.DB.Exec("DELETE FROM published_copy WHERE id=?", id).Error; e != nil {
				return e
			}
			return errors.New("delete failed")
		}
		_, e := r.RevokePublication(instance.ID, h.ID, req)
		return e
	})
	if err == nil {
		t.Fatal("expected deletion failure")
	}
	var count int64
	must(db.Table("published_copy").Count(&count).Error)
	if count != 1 {
		t.Fatal("delete escaped rollback")
	}
	must(transact(func(r *Runtime) error {
		r.DeletePublishedArtifact = func(id string) error { return r.DB.Exec("DELETE FROM published_copy WHERE id=?", id).Error }
		_, e := r.RevokePublication(instance.ID, h.ID, req)
		return e
	}))
	must(db.First(&final, "id=?", final.ID).Error)
	if final.Materials[0].PublishedArtifactID != "" || len(final.Materials) != 1 {
		t.Fatal("original material lost or association retained")
	}
	var unpublished int64
	must(db.Table("local_conversation_artifacts").Where("id=? AND status='unpublished' AND published_at IS NULL AND last_published_artifact_id IS NULL", association).Count(&unpublished).Error)
	if unpublished != 1 {
		t.Fatal("local artifact publication state was not cleared atomically")
	}
	must(transact(func(r *Runtime) error {
		r.DeletePublishedArtifact = func(string) error { t.Fatal("duplicate deletion"); return nil }
		_, e := r.RevokePublication(instance.ID, h.ID, req)
		return e
	}))
}
