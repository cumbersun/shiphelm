package workflowexecution

import (
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestDocumentUpdatesPostgres(t *testing.T) {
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

	must(db.AutoMigrate(&Instance{}, &Step{}, &Output{}, &Confirmation{}))
	must(db.Exec(`CREATE TABLE local_conversation_runs(id text,gateway_id text,workspace_ref text,conversation_id text); CREATE TABLE local_conversations(id text,workflow_step_id text); CREATE TABLE local_conversation_messages(conversation_id text,content_meta jsonb)`).Error)
	step := Step{ID: "s", NodeKey: "a", InstanceID: "i", StepOrder: 0, Status: "READY", InputRevision: 1}
	must(db.Create(&step).Error)
	must(db.Create(&Step{ID: "down", InstanceID: "i", StepOrder: 1}).Error)
	must(db.Create(&Output{ID: "o", StepID: "s", OutputID: "doc", InputRevision: 1, Materials: []DocumentMaterial{}}).Error)
	must(db.Exec(`INSERT INTO local_conversation_runs VALUES ('r1','g','w','c'),('r2','g','w','c'),('r3','g','w','c'),('r4','g','w','c')`).Error)
	node := Node{Outputs: []OutputDeclaration{{ID: "doc", Type: "FILE"}}}
	project := func(run string, seq int64, ref DocumentReference) string {
		body, _ := json.Marshal(map[string]any{"schemaVersion": 1, "instanceId": "i", "stepId": "s", "inputRevision": 1, "outputs": []DocumentResult{{OutputID: "doc", Type: "FILE", Materials: []DocumentReference{ref}}}})
		status := ""
		must(db.Transaction(func(tx *gorm.DB) error {
			var e error
			status, e = projectDocuments(tx, Instance{ID: "i"}, step, node, run, "```workflow-result\n"+string(body)+"\n```", seq)
			return e
		}))
		return status
	}
	ref := DocumentReference{Title: "plan", Operation: "create", LocalFileRef: &LocalDocumentRef{RelativePath: "docs/plan.md"}}
	ref.LocalFileRef.Evidence.Kind = "reply_link"
	if project("r1", 1, ref) != "SUCCEEDED" {
		t.Fatal("create failed")
	}
	var out Output
	must(db.First(&out, "id=?", "o").Error)
	first := out.Materials[0]
	ref.Operation = "update"
	ref.MaterialID = first.MaterialID
	ref.ExpectedContentVersion = first.ContentVersion
	if project("r2", 2, ref) != "SUCCEEDED" {
		t.Fatal("update failed")
	}
	must(db.First(&out, "id=?", "o").Error)
	if len(out.Materials) != 1 || out.Materials[0].MaterialID != first.MaterialID || out.Materials[0].Revision != 2 {
		t.Fatalf("duplicate update: %+v", out.Materials)
	}
	// A downstream message protects even an unconfirmed document.
	meta, _ := json.Marshal(map[string]any{"materials": []map[string]string{{"id": first.MaterialID}}})
	must(db.Exec(`INSERT INTO local_conversations VALUES ('down-c','down')`).Error)
	must(db.Exec(`INSERT INTO local_conversation_messages VALUES ('down-c',?::jsonb)`, string(meta)).Error)
	ref.ExpectedContentVersion = out.Materials[0].ContentVersion
	if project("r3", 3, ref) != "FAILED" {
		t.Fatal("referenced path overwritten")
	}
	ref.LocalFileRef.RelativePath = "docs/plan-v3.md"
	if project("r3", 3, ref) != "SUCCEEDED" {
		t.Fatal("protected fork failed")
	}
	must(db.First(&out, "id=?", "o").Error)
	if len(out.Materials) != 2 || out.Materials[0].ContentVersion != ref.ExpectedContentVersion || out.Materials[0].SupersededBy != out.Materials[1].MaterialID {
		t.Fatalf("history missing: %+v", out.Materials)
	}
	rt := Runtime{DB: db}
	must(rt.ProtectDocumentReferences([]MaterialRef{out.Materials[1].MaterialRef}))
	must(db.First(&out, "id=?", "o").Error)
	if !out.Materials[1].Referenced {
		t.Fatal("reference protection not persisted")
	}
	if e := rt.ProtectDocumentReferences([]MaterialRef{{OutputRecordID: "o", MaterialID: out.Materials[1].MaterialID, ContentVersion: "stale"}}); e == nil {
		t.Fatal("stale reference protected")
	}

	must(db.Create(&Instance{ID: "i", WorkItemID: "task"}).Error)
	rt.TaskID = "task"
	rt.Publication.Graph = json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"doc","type":"FILE"}]}],"edges":[]}`)
	catalog, e := rt.DocumentUpdateContext("i", "s")
	must(e)
	if len(catalog) != 2 || catalog[0]["historical"] != true || catalog[1]["protected"] != true || catalog[1]["materialId"] != out.Materials[1].MaterialID {
		t.Fatalf("update catalog: %+v", catalog)
	}
	// Confirmation protects a new revision independently of message references.
	must(db.Create(&Confirmation{ID: "confirm", InstanceID: "i", StepID: "s", MaterialSnapshot: []DocumentMaterial{out.Materials[1]}}).Error)
	ref.MaterialID = out.Materials[1].MaterialID
	ref.ExpectedContentVersion = out.Materials[1].ContentVersion
	if project("r4", 4, ref) != "FAILED" {
		t.Fatal("confirmed path overwritten")
	}
}
