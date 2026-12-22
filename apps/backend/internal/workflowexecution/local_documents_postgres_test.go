package workflowexecution

import (
	"context"
	"encoding/json"
	"fmt"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestLocalDocumentRegistrationAndAdoption(t *testing.T) {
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
	a, b := inst.Steps[0], inst.Steps[1]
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
	req := ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, MaterialVersions: versions()}
	if e := transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, req); return e }); e == nil {
		t.Fatal("required empty document accepted")
	}
	conv := uuid.NewString()
	must(db.Exec("ALTER TABLE local_conversation_runs ADD COLUMN workflow_tool_state jsonb").Error)
	gateway := uuid.NewString()
	must(db.Exec("INSERT INTO local_gateway_devices VALUES (?)", gateway).Error)
	must(db.Exec("INSERT INTO local_conversations VALUES (?,?,?,?,?,?)", conv, a.ID, task, user, uuid.NewString(), gateway).Error)
	run := uuid.NewString()
	body := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"prd","type":"FILE","materials":[{"title":"参考资料","metadata":{"basis":"需求依据"},"display":{"detailFields":[{"field":"basis","label":"关联说明"}]},"localFileRef":{"relativePath":"docs/context.md","evidence":{"kind":"reply_link"}}},{"title":"交互原型","localFileRef":{"relativePath":"docs/prototype.html","evidence":{"kind":"reply_link"}}}]}]}`, inst.ID, a.ID) + "\n```"
	must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,user_id,gateway_id,workspace_ref,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,?,?,'workspace','completed',?,'PENDING',1,1)", run, conv, user, gateway, body).Error)
	must(seedHistoricalDocumentReplies(context.Background(), db))
	var out Output
	for _, o := range getOutputs() {
		if o.OutputID == "prd" {
			out = o
		}
	}
	if len(out.Materials) != 2 || out.Materials[1].Type != "FILE" || out.Materials[1].LocalFileRef.RelativePath != "docs/prototype.html" {
		t.Fatalf("not projected: %+v", out)
	}
	m := out.Materials[0]
	if m.Metadata["basis"] != "需求依据" || m.Display == nil || m.Display.DetailFields[0].Field != "basis" {
		t.Fatal("display metadata was lost during persistence", m)
	}
	registerReq := RegisterDocumentRequest{MaterialRef: m.MaterialRef, ExpectedInputRevision: 1, Root: "/project"}
	register := func() error {
		return transact(func(r *Runtime) error { _, e := r.RegisterDocument(inst.ID, a.ID, registerReq); return e })
	}

	// Stored references must still match the producing Run and owned step.
	original := out.Materials[0]
	for _, mutate := range []func(*DocumentMaterial){
		func(m *DocumentMaterial) { m.SourceRunID = uuid.NewString() },
		func(m *DocumentMaterial) { m.ConversationID = uuid.NewString() },
		func(m *DocumentMaterial) { m.GatewayID = uuid.NewString() },
		func(m *DocumentMaterial) { m.WorkspaceRef = "other" },
		func(m *DocumentMaterial) {
			ref := *m.LocalFileRef
			ref.RelativePath = "../secret.md"
			m.LocalFileRef = &ref
		},
	} {
		out.Materials[0] = original
		mutate(&out.Materials[0])
		must(db.Save(&out).Error)
		if e := register(); e == nil {
			t.Fatal("invalid provenance accepted")
		}
	}
	out.Materials[0] = original
	must(db.Save(&out).Error)
	if e := transact(func(r *Runtime) error {
		r.ActorID = uuid.NewString()
		_, e := r.RegisterDocument(inst.ID, a.ID, registerReq)
		return e
	}); e == nil {
		t.Fatal("foreign actor accepted")
	}
	if e := transact(func(r *Runtime) error {
		r.TaskID = uuid.NewString()
		_, e := r.RegisterDocument(inst.ID, a.ID, registerReq)
		return e
	}); e == nil {
		t.Fatal("foreign task accepted")
	}
	must(register()) // Regression: no prose link, only the persisted workflow output.
	must(db.Where("id=?", out.ID).First(&out).Error)
	if out.Materials[0].ArtifactID == "" {
		t.Fatal("missing artifact")
	}
	published := uuid.NewString()
	must(db.Exec("UPDATE local_conversation_artifacts SET status='published', published_at=now(), last_published_artifact_id=? WHERE id=?", published, out.Materials[0].ArtifactID).Error)
	detail, e := rt.Detail(inst.ID, a.ID)
	must(e)
	foundPublished := false
	for _, o := range detail["outputs"].([]Output) {
		for _, m := range o.Materials {
			if m.PublishedArtifactID == published {
				foundPublished = true
			}
		}
	}
	if !foundPublished {
		t.Fatal("published file update target missing")
	}
	version := out.MaterialVersion
	must(register())
	must(db.Where("id=?", out.ID).First(&out).Error)
	if out.MaterialVersion != version {
		t.Fatal("retry not idempotent")
	}
	if e := lc.NewArtifactRegistry(db).Sync(context.Background(), user, task, []lc.ArtifactEvidence{{RunID: run, Source: "workflow_output", RawPath: "secret.md", Root: "/project"}}); e == nil {
		t.Fatal("forged public evidence accepted")
	}
	for _, mutate := range []func(*RegisterDocumentRequest){func(r *RegisterDocumentRequest) { r.Root = "/project/../other" }, func(r *RegisterDocumentRequest) { r.MaterialID = uuid.NewString() }, func(r *RegisterDocumentRequest) { r.ContentVersion = "other" }} {
		bad := registerReq
		mutate(&bad)
		if e := transact(func(r *Runtime) error { _, e := r.RegisterDocument(inst.ID, a.ID, bad); return e }); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
	must(transact(func(r *Runtime) error {
		_, e := r.SelectDocument(inst.ID, a.ID, SelectDocumentRequest{ExpectedInputRevision: 1, ExpectedMaterialVersion: version, OutputRecordID: out.ID, MaterialID: m.MaterialID, Selected: true})
		return e
	}))
	req.MaterialVersions = versions()
	req.IdempotencyKey = uuid.NewString()
	must(transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, req); return e }))
	must(transact(func(r *Runtime) error { _, e := r.Init(inst.ID, b.ID, 1); return e }))
	var next Step
	must(db.Where("id=?", b.ID).First(&next).Error)
	if len(next.InputSnapshot.UpstreamMaterials) != 2 {
		t.Fatal("previous-step file was not automatically attached")
	}
	_, _, e = rt.UpstreamDocument(m.MaterialRef, inst.ID)
	must(e)
}
