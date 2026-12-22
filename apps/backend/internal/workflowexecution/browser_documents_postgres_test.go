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

func TestBrowserDocumentPostgres(t *testing.T) {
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
 CREATE TABLE local_gateway_devices(id uuid PRIMARY KEY,user_id uuid,revoked_at timestamptz);
 CREATE TABLE local_conversations(id uuid PRIMARY KEY,workflow_step_id uuid,work_item_id uuid);
 CREATE TABLE local_conversation_runs(id uuid PRIMARY KEY,conversation_id uuid,status text,final_text text,workflow_projection_status text,workflow_projection_error text,workflow_input_revision bigint,workflow_request_sequence bigint,workflow_projection_retry_at timestamptz,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now());`).Error)
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261019_workflow_documents.sql", "20261019_workflow_documents.sql", "20261023_workflow_restart_latest.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	user, task, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","name":"方案","type":"FILE","required":true},{"id":"notes","name":"参考","type":"TEXT"}]},{"id":"b","type":"agent","outputs":[{"id":"html","name":"原型","type":"HTML"}]}],"edges":[{"source":"a","target":"b"}]}`)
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

	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		t.Fatal("local add accessed uploaded artifacts")
		return ManualArtifact{}, nil
	}
	local := BrowserDocument{ID: uuid.NewString(), Name: "local.md", Size: 12, SHA256: strings.Repeat("a", 64)}
	var out Output
	must(db.Where("step_id=? AND output_id='prd'", a.ID).First(&out).Error)
	req := AddDocumentRequest{LocalFile: &local, OutputID: "prd", ExpectedInputRevision: 1, ExpectedMaterialVersion: out.MaterialVersion}
	add := func() error {
		return transact(func(r *Runtime) error { _, e := r.AddDocument(inst.ID, a.ID, req); return e })
	}
	must(add())
	must(add())
	must(db.First(&out, "id=?", out.ID).Error)
	if len(out.Materials) != 1 || out.Materials[0].PublishedArtifactID != "" || out.Materials[0].SourceType != "BROWSER_FILE" || out.Materials[0].ManualArtifact != nil {
		t.Fatalf("not a local reference: %+v", out.Materials)
	}

	// Editing updates immutable browser storage metadata under the same
	// material identity, and stale clients cannot overwrite the replacement.
	original := out.Materials[0].MaterialRef
	edited := BrowserDocument{ID: uuid.NewString(), Name: local.Name, Size: 18, SHA256: strings.Repeat("c", 64)}
	edit := AddDocumentRequest{LocalFile: &edited, OutputID: "prd", ExpectedInputRevision: 1, ExpectedMaterialVersion: out.MaterialVersion, Replace: &original}
	must(transact(func(r *Runtime) error { _, e := r.AddDocument(inst.ID, a.ID, edit); return e }))
	must(db.First(&out, "id=?", out.ID).Error)
	if len(out.Materials) != 1 || out.Materials[0].MaterialID != original.MaterialID || out.Materials[0].BrowserFile.ID != edited.ID || out.Materials[0].ContentVersion != edited.SHA256 {
		t.Fatal("edited file metadata not replaced")
	}
	staleFile := edited
	staleFile.ID = uuid.NewString()
	stale := edit
	stale.LocalFile = &staleFile
	if transact(func(r *Runtime) error { _, e := r.AddDocument(inst.ID, a.ID, stale); return e }) == nil {
		t.Fatal("stale edit accepted")
	}
	local = edited

	gatewayID := uuid.NewString()
	native := GatewayDocument{BrowserDocument: BrowserDocument{ID: uuid.NewString(), Name: "notes.txt", Size: 12, SHA256: strings.Repeat("d", 64)}, GatewayID: gatewayID, WorkspaceRef: "file_" + uuid.NewString(), Path: "/Users/user/docs/notes.txt"}
	var notes Output
	must(db.Where("step_id=? AND output_id='notes'", a.ID).First(&notes).Error)
	nativeReq := AddDocumentRequest{GatewayFile: &native, OutputID: "notes", ExpectedInputRevision: 1, ExpectedMaterialVersion: notes.MaterialVersion}
	nativeAdd := func() error {
		return transact(func(r *Runtime) error { _, e := r.AddDocument(inst.ID, a.ID, nativeReq); return e })
	}
	if nativeAdd() == nil {
		t.Fatal("unowned Gateway accepted")
	}
	must(db.Exec("INSERT INTO local_gateway_devices(id,user_id) VALUES (?,?)", gatewayID, user).Error)
	must(nativeAdd())
	must(nativeAdd())
	must(db.First(&notes, "id=?", notes.ID).Error)
	if len(notes.Materials) != 1 || notes.Materials[0].GatewayFile == nil || notes.Materials[0].FilePath != native.Path || !notes.Materials[0].ManuallyAdded() {
		t.Fatal("native association missing", notes.Materials)
	}
	content, e := rt.DocumentContent(inst.ID, a.ID, notes.Materials[0].MaterialRef)
	must(e)
	if !strings.Contains(content, native.Path) {
		t.Fatal(content)
	}
	var outputs []Output
	must(db.Where("step_id=?", a.ID).Find(&outputs).Error)
	versions := map[string]int64{}
	for _, o := range outputs {
		versions[o.ID] = o.MaterialVersion
	}
	must(transact(func(r *Runtime) error {
		_, e := r.ConfirmDocuments(inst.ID, a.ID, ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, MaterialVersions: versions})
		return e
	}))
	// Upload is an explicit later action, including after node confirmation.
	artifactID := uuid.NewString()
	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		return ManualArtifact{ID: artifactID, Kind: "FILE", FileName: local.Name, Checksum: "sha256:" + local.SHA256}, nil
	}
	goodResolver := rt.ResolveManualArtifact
	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		return ManualArtifact{ID: artifactID, Kind: "FILE", FileName: local.Name, Checksum: strings.Repeat("b", 64)}, nil
	}
	if e := transact(func(r *Runtime) error {
		_, e := r.PublishBrowserDocument(inst.ID, a.ID, PublishBrowserDocumentRequest{MaterialRef: out.Materials[0].MaterialRef, ArtifactID: artifactID})
		return e
	}); e == nil {
		t.Fatal("different file published")
	}
	rt.ResolveManualArtifact = goodResolver
	must(transact(func(r *Runtime) error {
		_, e := r.PublishBrowserDocument(inst.ID, a.ID, PublishBrowserDocumentRequest{MaterialRef: out.Materials[0].MaterialRef, ArtifactID: artifactID})
		return e
	}))
	must(db.First(&out, "id=?", out.ID).Error)
	if out.Materials[0].PublishedArtifactID != artifactID {
		t.Fatal("upload association missing")
	}
	rt.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		return ManualArtifact{ID: artifactID, Kind: "FILE", FileName: native.Name, Checksum: "sha256:" + strings.Repeat("e", 64)}, nil
	}
	publishNative := PublishBrowserDocumentRequest{MaterialRef: notes.Materials[0].MaterialRef, ArtifactID: artifactID, SHA256: strings.Repeat("e", 64)}
	must(transact(func(r *Runtime) error { _, e := r.PublishBrowserDocument(inst.ID, a.ID, publishNative); return e }))
	publishNative.SHA256 = strings.Repeat("f", 64)
	if transact(func(r *Runtime) error { _, e := r.PublishBrowserDocument(inst.ID, a.ID, publishNative); return e }) == nil {
		t.Fatal("wrong uploaded checksum accepted")
	}

}
