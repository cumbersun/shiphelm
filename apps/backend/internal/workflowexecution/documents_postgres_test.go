package workflowexecution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

func TestDocumentPostgresClosure(t *testing.T) {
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
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","name":"方案","type":"MARKDOWN","required":true},{"id":"notes","name":"参考","type":"TEXT","required":true}]},{"id":"b","type":"agent","outputs":[{"id":"html","name":"原型","type":"HTML"}]}],"edges":[{"source":"a","target":"b"}]}`)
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
	must(db.Exec("INSERT INTO local_conversations VALUES (?,?,?)", conv, a.ID, task).Error)
	addRun := func(seq int, body string) string {
		t.Helper()
		id := uuid.NewString()
		text := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"prd","type":"MARKDOWN","content":%q}]}`, inst.ID, a.ID, body) + "\n```"
		must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,'completed',?,'PENDING',1,?)", id, conv, text, seq).Error)
		must(seedHistoricalDocumentReplies(context.Background(), db))
		return id
	}
	failedRun := uuid.NewString()
	rejected := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"prd","type":"MARKDOWN","delivery":"MATERIALS","materials":[{"title":"列表","localFileRef":"requirements.md"}]}]}`, inst.ID, a.ID) + "\n```"
	must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,'completed',?,'PENDING',1,0)", failedRun, conv, rejected).Error)
	must(ProjectCompletedRuns(context.Background(), db))
	var failure struct{ WorkflowProjectionStatus, WorkflowProjectionError string }
	must(db.Table("local_conversation_runs").Where("id=?", failedRun).Take(&failure).Error)
	if failure.WorkflowProjectionStatus != "FAILED" || !strings.Contains(failure.WorkflowProjectionError, "登记工具") {
		t.Fatalf("missing actionable rejection: %+v", failure)
	}
	for _, output := range getOutputs() {
		if len(output.Materials) != 0 {
			t.Fatal("registered rejected result")
		}
	}
	var rejectedStep Step
	must(db.Where("id=?", a.ID).First(&rejectedStep).Error)
	if rejectedStep.Status != "READY" {
		t.Fatalf("rejected result advanced step: %s", rejectedStep.Status)
	}
	run := addRun(1, "# 初稿")
	outputs := getOutputs()
	var out Output
	for _, o := range outputs {
		if o.OutputID == "prd" {
			out = o
		}
	}
	if len(out.Materials) != 1 {
		t.Fatal("document not projected", out)
	}
	material := out.Materials[0]
	if material.Selected {
		t.Fatal("auto adoption")
	}
	// Explicit final adoption persists the uploaded INLINE version and rejects different bytes.
	artifactID := uuid.NewString()
	sum := sha256.Sum256([]byte("# 初稿"))
	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		return ManualArtifact{ID: artifactID, Kind: "FILE", Checksum: "wrong"}, nil
	}
	publish := func() error {
		return transact(func(r *Runtime) error {
			_, err := r.PublishBrowserDocument(inst.ID, a.ID, PublishBrowserDocumentRequest{MaterialRef: material.MaterialRef, ArtifactID: artifactID})
			return err
		})
	}
	if err := publish(); err == nil {
		t.Fatal("accepted mismatched inline upload")
	}
	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		return ManualArtifact{ID: artifactID, Kind: "FILE", Checksum: "sha256:" + hex.EncodeToString(sum[:])}, nil
	}
	must(publish())
	must(publish())
	reviewed, err := rt.ReviewDocuments(inst.ID, a.ID)
	must(err)
	if len(reviewed) != 1 || reviewed[0].PublishedArtifactID != artifactID {
		t.Fatal("missing persisted inline publication", reviewed)
	}
	// Replayed projection never duplicates a document.
	must(db.Exec("UPDATE local_conversation_runs SET workflow_projection_status='PENDING' WHERE id=?", run).Error)
	must(ProjectCompletedRuns(context.Background(), db))
	for _, o := range getOutputs() {
		if o.OutputID == "prd" && len(o.Materials) != 1 {
			t.Fatal("duplicated projection")
		}
	}
	selectReq := SelectDocumentRequest{ExpectedInputRevision: 1, ExpectedMaterialVersion: out.MaterialVersion, OutputRecordID: out.ID, MaterialID: material.MaterialID, Selected: true}
	must(transact(func(r *Runtime) error { _, e := r.SelectDocument(inst.ID, a.ID, selectReq); return e }))
	if e := transact(func(r *Runtime) error { _, e := r.SelectDocument(inst.ID, a.ID, selectReq); return e }); e == nil {
		t.Fatal("stale selection accepted")
	}
	if _, e := rt.DocumentContent(inst.ID, b.ID, material.MaterialRef); e != nil {
		t.Fatal("previous-step file preview rejected", e)
	}
	req.MaterialVersions = versions()
	req.IdempotencyKey = uuid.NewString()
	var receipt Values
	must(transact(func(r *Runtime) error { var e error; receipt, e = r.ConfirmDocuments(inst.ID, a.ID, req); return e }))
	must(transact(func(r *Runtime) error {
		replay, e := r.ConfirmDocuments(inst.ID, a.ID, req)
		if e == nil && Hash(replay) != Hash(receipt) {
			t.Fatal("changed replay")
		}
		return e
	}))
	addRun(3, "# 先完成的新会话稿")
	// Another conversation with an older request sequence finishes after this node was confirmed.
	conv = uuid.NewString()
	must(db.Exec("INSERT INTO local_conversations VALUES (?,?,?)", conv, a.ID, task).Error)
	late := addRun(2, "# 晚到新稿")
	must(db.Exec("UPDATE local_conversation_runs SET workflow_projection_status='PENDING' WHERE id=?", late).Error)
	must(ProjectCompletedRuns(context.Background(), db))
	for _, o := range getOutputs() {
		if o.OutputID == "prd" && len(o.Materials) != 3 {
			t.Fatalf("late result lost or duplicated: %+v", o.Materials)
		}
	}
	must(transact(func(r *Runtime) error { _, e := r.Init(inst.ID, b.ID, 1); return e }))
	var step Step
	must(db.Where("id=?", b.ID).First(&step).Error)
	if len(step.InputSnapshot.UpstreamMaterials) != 3 {
		t.Fatal("previous files must all be carried by default", step.InputSnapshot)
	}
	m, body, e := rt.UpstreamDocument(material.MaterialRef, inst.ID)
	must(e)
	if body != "# 初稿" || m.SourceRunID != run {
		t.Fatal("wrong selected body", body)
	}
	selectReq.ExpectedMaterialVersion = versions()[out.ID]
	if e := transact(func(r *Runtime) error { _, e := r.SelectDocument(inst.ID, a.ID, selectReq); return e }); e == nil {
		t.Fatal("confirmed selection mutable")
	}
	var bOutputs []Output
	must(db.Where("step_id=?", b.ID).Find(&bOutputs).Error)
	final := ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 2, ExpectedStepVersion: 3, ExpectedInputRevision: 1, MaterialVersions: map[string]int64{bOutputs[0].ID: 1}}
	if e := transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, b.ID, final); return e }); e == nil {
		t.Fatal("empty optional output accepted without skip")
	}
	must(db.Model(&Output{}).Where("id=?", bOutputs[0].ID).Update("materials", `[{"materialId":"final","sourceType":"INLINE","type":"HTML","content":"<h1>完成</h1>"}]`).Error)
	if err := transact(func(r *Runtime) error {
		r.CompleteTask = func() error { return fmt.Errorf("completion failed") }
		_, e := r.ConfirmDocuments(inst.ID, b.ID, final)
		return e
	}); err == nil {
		t.Fatal("completion failure ignored")
	}
	afterFailure, e := rt.Latest()
	must(e)
	if afterFailure.Status != "ACTIVE" || afterFailure.Steps[1].Status != "READY" {
		t.Fatal("document confirmation did not rollback")
	}
	must(transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, b.ID, final); return e }))
	inst, e = rt.Latest()
	must(e)
	if inst.Status != "COMPLETED" {
		t.Fatal("not completed")
	}
}

func TestEmptyDocumentSkipPostgres(t *testing.T) {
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
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","stepGate":{"allowEmptyDocuments":true},"outputs":[{"id":"prd","name":"方案","type":"MARKDOWN","required":true},{"id":"notes","name":"参考","type":"TEXT","required":true}]},{"id":"b","type":"agent","stepGate":{"allowEmptyDocuments":true},"outputs":[{"id":"html","name":"原型","type":"HTML"}]}],"edges":[{"source":"a","target":"b"}]}`)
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

	// Explicit confirmation is required; the switch alone cannot advance the step.
	raw, _ := json.Marshal(req)
	var fields map[string]interface{}
	must(json.Unmarshal(raw, &fields))
	fields["skipEmptyDocuments"] = true
	raw, _ = json.Marshal(fields)
	must(json.Unmarshal(raw, &req))

	if e := transact(func(r *Runtime) error {
		r.Publication.Graph = json.RawMessage(strings.ReplaceAll(string(graph), `"allowEmptyDocuments":true`, `"allowEmptyDocuments":false`))
		_, e := r.ConfirmDocuments(inst.ID, a.ID, req)
		return e
	}); e == nil {
		t.Fatal("disabled skip accepted")
	}
	// Even an unreadable local file means this is not an empty node.
	partial := getOutputs()[0]
	must(db.Model(&Output{}).Where("id=?", partial.ID).Update("materials", `[{"sourceType":"LOCAL_FILE","materialId":"pending"}]`).Error)
	if e := transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, req); return e }); e == nil {
		t.Fatal("partial materials bypassed requirements")
	}
	must(db.Model(&Output{}).Where("id=?", partial.ID).Update("materials", `[]`).Error)
	stale := req
	stale.ExpectedStepVersion++
	if e := transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, stale); return e }); e == nil {
		t.Fatal("stale skip accepted")
	}
	var receipt Values
	must(transact(func(r *Runtime) error { var e error; receipt, e = r.ConfirmDocuments(inst.ID, a.ID, req); return e }))
	must(transact(func(r *Runtime) error {
		replay, e := r.ConfirmDocuments(inst.ID, a.ID, req)
		if e == nil && Hash(replay) != Hash(receipt) {
			t.Fatal("skip replay changed")
		}
		return e
	}))
	var confirmation Confirmation
	must(db.Where("step_id=?", a.ID).First(&confirmation).Error)
	if confirmation.Action != "SKIP_EMPTY_DOCUMENTS" || len(confirmation.MaterialSnapshot) != 0 {
		t.Fatal("skip audit missing", confirmation)
	}
	inst, e = rt.Latest()
	must(e)
	if inst.CurrentStepID == nil || *inst.CurrentStepID != b.ID || inst.Steps[0].Status != "CONFIRMED" {
		t.Fatal("skip did not advance")
	}
	must(transact(func(r *Runtime) error { _, e := r.Init(inst.ID, b.ID, 1); return e }))
	inst, e = rt.Latest()
	must(e)
	var outputs []Output
	must(db.Where("step_id=?", b.ID).Find(&outputs).Error)
	req.IdempotencyKey = uuid.NewString()
	req.ExpectedInstanceVersion = inst.StateVersion
	req.ExpectedStepVersion = inst.Steps[1].StateVersion
	req.MaterialVersions = map[string]int64{outputs[0].ID: outputs[0].MaterialVersion}
	if e := transact(func(r *Runtime) error {
		r.CompleteTask = func() error { return fmt.Errorf("completion failed") }
		_, e := r.ConfirmDocuments(inst.ID, b.ID, req)
		return e
	}); e == nil {
		t.Fatal("completion failure ignored")
	}
	must(transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, b.ID, req); return e }))
	inst, e = rt.Latest()
	must(e)
	if inst.Status != "COMPLETED" {
		t.Fatal("final skip did not complete")
	}
}
