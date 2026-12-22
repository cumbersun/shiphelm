package workflowexecution

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"strings"
	"testing"
)

func TestExternalLinkMaterialPostgres(t *testing.T) {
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
	schema := "workflow_local_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE work_items(id uuid PRIMARY KEY,status text DEFAULT 'pending'); CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version int,graph jsonb); CREATE TABLE requirement_nodes(id uuid,default_task_rules jsonb);
 CREATE TABLE local_gateway_devices(id uuid PRIMARY KEY); CREATE TABLE local_conversations(id uuid PRIMARY KEY,workflow_step_id uuid,work_item_id uuid,user_id uuid,requirement_id uuid,gateway_id uuid);
 CREATE TABLE local_conversation_runs(id uuid PRIMARY KEY,conversation_id uuid,user_id uuid,gateway_id uuid,workspace_ref text,finished_at timestamptz,assistant_message_id uuid,status text,final_text text,workflow_projection_status text,workflow_projection_error text,workflow_input_revision bigint,workflow_request_sequence bigint,workflow_projection_retry_at timestamptz,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now());`).Error)
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261019_workflow_documents.sql", "add_local_conversation_artifacts.sql", "add_local_artifact_deleted_at.sql", "20261023_workflow_restart_latest.sql", "20261027_workflow_document_repair.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	user, task, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","name":"方案","type":"MARKDOWN","required":true,"delivery":"MATERIALS"},{"id":"notes","name":"参考","type":"TEXT"}]},{"id":"b","type":"agent","outputs":[{"id":"html","name":"原型","type":"HTML"}]}],"edges":[{"source":"a","target":"b"}]}`)
	must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
	must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, pub).Error)
	rt := Runtime{DB: db, TaskID: task, ActorID: user, Publication: Publication{ID: pub, Graph: graph}, ReadValues: func() (Values, error) { return Values{"title": "需求"}, nil }, WriteValues: func(Values) error { t.Fatal("document wrote business fields"); return nil }, CompleteTask: func() error { return nil }}
	transact := func(fn func(*Runtime) error) error {
		return db.Transaction(func(tx *gorm.DB) error { r := rt; r.DB = tx; return fn(&r) })
	}
	must(transact(func(r *Runtime) error { _, e := r.Create(uuid.NewString()); return e }))
	inst, e := rt.Latest()
	must(e)
	a := inst.Steps[0]
	must(transact(func(r *Runtime) error { _, e := r.Init(inst.ID, a.ID, 1); return e }))
	getOutputs := func() []Output {
		t.Helper()
		var outputs []Output
		must(db.Where("step_id=?", a.ID).Order("output_id").Find(&outputs).Error)
		return outputs
	}
	versions := func() map[string]int64 {
		v := map[string]int64{}
		for _, o := range getOutputs() {
			v[o.ID] = o.MaterialVersion
		}
		return v
	}

	conv := uuid.NewString()
	must(db.Exec("INSERT INTO local_conversations(id,workflow_step_id,work_item_id,user_id) VALUES (?,?,?,?)", conv, a.ID, task, user).Error)
	run := uuid.NewString()
	text := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"prd","type":"FILE","materials":[{"title":"参考链接","url":"https://example.com/item","metadata":{"note":"关联依据"},"display":{"detailFields":[{"field":"note","label":"说明"}]}}]}]}`, inst.ID, a.ID) + "\n```"
	must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,user_id,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,?,'completed',?,'PENDING',1,1)", run, conv, user, text).Error)
	must(seedHistoricalDocumentReplies(context.Background(), db))
	var out Output
	must(db.Where("step_id=? AND output_id='prd'", a.ID).First(&out).Error)
	if len(out.Materials) != 1 || out.Materials[0].URL != "https://example.com/item" || out.Materials[0].Metadata["note"] != "关联依据" {
		t.Fatal(out)
	}
	content, err := rt.DocumentContent(inst.ID, a.ID, out.Materials[0].MaterialRef)
	must(err)
	if !strings.Contains(content, "https://example.com/item") || !strings.Contains(content, "未读取") {
		t.Fatal(content)
	}
	must(seedHistoricalDocumentReplies(context.Background(), db))
	must(db.Where("id=?", out.ID).First(&out).Error)
	if len(out.Materials) != 1 {
		t.Fatal("duplicate replay")
	}
	req := ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, MaterialVersions: versions()}
	must(transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, req); return e }))
	var confirmation Confirmation
	must(db.Where("step_id=?", a.ID).First(&confirmation).Error)
	if len(confirmation.MaterialSnapshot) != 1 || confirmation.MaterialSnapshot[0].MaterialID != out.Materials[0].MaterialID {
		t.Fatal(confirmation)
	}
}
