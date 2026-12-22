package workflowexecution

import (
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"strings"
	"testing"
)

func TestManualDocumentsPostgres(t *testing.T) {
	for typ, filename := range map[string]string{"FILE": "plan.pdf", "MARKDOWN": "plan.md", "HTML": "plan.html", "TEXT": "plan.txt"} {
		t.Run(typ, func(t *testing.T) { testManualDocumentsWithoutAI(t, typ, filename) })
	}
}
func testManualDocumentsWithoutAI(t *testing.T, typ, filename string) {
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
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261019_workflow_documents.sql", "20261019_workflow_documents.sql", "20261023_workflow_restart_latest.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	user, task, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","name":"方案","type":"FILE","required":true},{"id":"notes","name":"参考","type":"TEXT"}]},{"id":"b","type":"agent","stepGate":{"allowEmptyDocuments":true},"outputs":[{"id":"html","name":"原型","type":"HTML"}]}],"edges":[{"source":"a","target":"b"}]}`)
	graph = json.RawMessage(strings.Replace(string(graph), `"type":"FILE","required":true`, `"type":"`+typ+`","required":true`, 1))
	must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
	must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, pub).Error)
	rt := Runtime{DB: db, TaskID: task, ActorID: user, Publication: Publication{ID: pub, Graph: graph}, ReadValues: func() (Values, error) { return Values{"title": "需求"}, nil }, WriteValues: func(Values) error { t.Fatal("document wrote business fields"); return nil }, CompleteTask: func() error { return nil }}
	transact := func(fn func(*Runtime) error) error {
		return db.Transaction(func(tx *gorm.DB) error {
			r := rt
			r.DB = tx
			if rt.StartTask != nil {
				r.StartTask = func() error {
					if e := rt.StartTask(); e != nil {
						return e
					}
					return tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error
				}
			}
			return fn(&r)
		})
	}
	must(transact(func(r *Runtime) error { _, e := r.Create(uuid.NewString()); return e }))
	inst, e := rt.Latest()
	must(e)
	a := inst.Steps[0]
	must(transact(func(r *Runtime) error { _, e := r.Init(inst.ID, a.ID, 1); return e }))

	artifact := ManualArtifact{ID: uuid.NewString(), Kind: "FILE", FileName: filename, Title: "方案", Version: "v1"}
	if typ != "FILE" {
		// These required outputs are satisfied by links alone, with no AI or local file.
		artifact.Kind = "LINK"
		artifact.URL = "https://test.feishu.cn/docx/original"
	}
	rt.ResolveManualArtifact = func(id string) (ManualArtifact, error) {
		if id != artifact.ID {
			return ManualArtifact{}, fail(404, "NOT_FOUND", "missing")
		}
		return artifact, nil
	}
	var out Output
	must(db.Where("step_id=? AND output_id='prd'", a.ID).First(&out).Error)
	req := AddDocumentRequest{ArtifactID: artifact.ID, OutputID: "prd", ExpectedInputRevision: 1, ExpectedMaterialVersion: out.MaterialVersion}
	add := func() error {
		return transact(func(r *Runtime) error { _, e := r.AddDocument(inst.ID, a.ID, req); return e })
	}
	// A failed domain update rolls back output registration too.
	rt.StartTask = func() error { return fail(409, "FAILED", "state failure") }
	if add() == nil {
		t.Fatal("start failure ignored")
	}
	var unchanged Output
	must(db.First(&unchanged, "id=?", out.ID).Error)
	if len(unchanged.Materials) != 0 {
		t.Fatal("registration not rolled back")
	}
	rt.StartTask = func() error { return nil }
	must(add())
	must(add())
	must(db.First(&out, "id=?", out.ID).Error)
	if len(out.Materials) == 1 && out.Materials[0].PublishedArtifactID != "" {
		t.Fatal("source reference must not be adopted as a final copy")
	}
	if len(out.Materials) != 1 || out.MaterialVersion != req.ExpectedMaterialVersion+1 {
		t.Fatalf("duplicate registration: %+v", out)
	}
	artifact = ManualArtifact{ID: uuid.NewString(), Kind: "LINK", URL: "https://test.feishu.cn/docx/123", Title: "在线方案", Version: "v2"}
	req.ArtifactID = artifact.ID
	if add() == nil {
		t.Fatal("stale version accepted")
	}
	req.ExpectedMaterialVersion = out.MaterialVersion
	must(add())
	// Both references survive serialization; confirmation needs no conversation or Run.
	first := out.Materials[0].ManualArtifact
	rt.ResolveManualArtifact = func(id string) (ManualArtifact, error) {
		if id == first.ID {
			return *first, nil
		}
		if id == artifact.ID {
			return artifact, nil
		}
		return ManualArtifact{}, fail(404, "NOT_FOUND", "missing")
	}
	// Missing/deleted references must block confirmation rather than satisfy required output.
	var status string
	must(db.Table("work_items").Select("status").Where("id=?", task).Scan(&status).Error)
	if status != "in_progress" {
		t.Fatal(status)
	}
	var outputs []Output
	must(db.Where("step_id=?", a.ID).Find(&outputs).Error)
	versions := map[string]int64{}
	for _, o := range outputs {
		versions[o.ID] = o.MaterialVersion
	}
	confirm := ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, MaterialVersions: versions}
	resolver := rt.ResolveManualArtifact
	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) { return ManualArtifact{}, fail(404, "NOT_FOUND", "deleted") }
	if e := transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, confirm); return e }); e == nil {
		t.Fatal("deleted document accepted")
	}
	rt.ResolveManualArtifact = resolver
	must(transact(func(r *Runtime) error { _, e := r.ConfirmDocuments(inst.ID, a.ID, confirm); return e }))
	var after Step
	must(db.First(&after, "id=?", a.ID).Error)
	if after.Status != "CONFIRMED" {
		t.Fatal(after.Status)
	}
	var next Step
	must(db.First(&next, "id=?", inst.Steps[1].ID).Error)
	if next.Status != "READY" {
		t.Fatal(next.Status)
	}
	if add() == nil {
		t.Fatal("confirmed node accepted addition")
	}
	// The final document node can also complete the task without starting AI.
	completed := false
	rt.CompleteTask = func() error { completed = true; return nil }
	must(transact(func(r *Runtime) error { _, e := r.Init(inst.ID, next.ID, next.InputRevision); return e }))
	var finalInstance Instance
	must(db.First(&finalInstance, "id=?", inst.ID).Error)
	must(db.First(&next, "id=?", next.ID).Error)
	var finalOutputs []Output
	must(db.Where("step_id=?", next.ID).Find(&finalOutputs).Error)
	finalVersions := map[string]int64{}
	for _, o := range finalOutputs {
		finalVersions[o.ID] = o.MaterialVersion
	}
	must(transact(func(r *Runtime) error {
		_, e := r.ConfirmDocuments(inst.ID, next.ID, ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: finalInstance.StateVersion, ExpectedStepVersion: next.StateVersion, ExpectedInputRevision: next.InputRevision, MaterialVersions: finalVersions, SkipEmptyDocuments: true})
		return e
	}))
	if !completed {
		t.Fatal("task completion not invoked")
	}

}
