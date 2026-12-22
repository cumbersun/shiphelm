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

func TestJSONOutputsPostgres(t *testing.T) {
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
	schema := "workflow_json_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)

	must(db.AutoMigrate(&Instance{}, &Step{}, &Output{}, &Confirmation{}))
	must(db.Exec(`CREATE TABLE local_conversation_runs(id text PRIMARY KEY,gateway_id text,workspace_ref text,conversation_id text,final_text text,workflow_input_revision bigint,status text); CREATE TABLE local_conversations(id text,workflow_step_id text,work_item_id text); CREATE TABLE local_conversation_messages(conversation_id text,content_meta jsonb)`).Error)

	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"history","name":"历史需求","type":"JSON","jsonSchema":{"type":"object","required":["requirements"],"properties":{"requirements":{"type":"array","items":{"type":"object"}}}}},{"id":"doc","type":"MARKDOWN"}]}],"edges":[]}`)
	nodes, err := ParseGraph(graph)
	must(err)
	instance := Instance{ID: "i", WorkItemID: "task", Status: "ACTIVE"}
	step := Step{ID: "s", NodeKey: "a", InstanceID: "i", Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1}}
	must(db.Create(&instance).Error)
	must(db.Create(&step).Error)
	must(db.Exec("INSERT INTO local_conversations VALUES ('conversation','s','task')").Error)
	for _, id := range []string{"history", "doc"} {
		must(db.Create(&Output{ID: id, StepID: "s", OutputID: id, InputRevision: 1, Materials: []DocumentMaterial{}, DraftValues: Values{}}).Error)
	}
	project := func(run string, seq int64, results []DocumentResult) string {
		body, _ := json.Marshal(map[string]any{"schemaVersion": 1, "instanceId": "i", "stepId": "s", "inputRevision": 1, "outputs": results})
		must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,final_text,workflow_input_revision,status) VALUES (?,'conversation',?,1,'completed') ON CONFLICT DO NOTHING", run, "```workflow-result\n"+string(body)+"\n```").Error)
		status := ""
		must(db.Transaction(func(tx *gorm.DB) error {
			var e error
			status, e = projectDocuments(tx, instance, step, nodes[0], run, "```workflow-result\n"+string(body)+"\n```", seq)
			return e
		}))
		return status
	}
	initial := []DocumentResult{{OutputID: "history", Type: "JSON", Data: json.RawMessage(`{"requirements":[{"title":"需求","url":"https://codriver.example/requirements/1"}],"limitations":["初次"]}`)}, {OutputID: "doc", Type: "MARKDOWN", Content: "正文"}}
	if project("r1", 1, initial) != "SUCCEEDED" {
		t.Fatal("mixed output rejected")
	}
	next := []DocumentResult{{OutputID: "history", Type: "JSON", Data: json.RawMessage(`{"requirements":[]}`)}}
	if project("r2", 2, next) != "SUCCEEDED" {
		t.Fatal("JSON update failed")
	}
	var out Output
	must(db.First(&out, "id=?", "history").Error)
	version := out.MaterialVersion
	project("r2", 2, next)
	project("old", 1, initial[:1])
	must(db.First(&out, "id=?", "history").Error)
	if out.MaterialVersion != version || len(out.Materials) != 0 || out.DraftValues["limitations"] != nil || len(out.DraftValues["requirements"].([]any)) != 0 {
		t.Fatalf("replay or stale data: %+v", out)
	}
	rt := Runtime{DB: db, TaskID: "task", Publication: Publication{Graph: graph}}
	oldRef := MaterialRef{OutputRecordID: "history", MaterialID: "history", ContentVersion: "run:r1:history"}
	_, oldBody, e := rt.UpstreamDocument(oldRef, "i")
	must(e)
	if !strings.Contains(oldBody, "初次") {
		t.Fatal("upstream JSON version drifted", oldBody)
	}
	must(rt.ProtectDocumentReferences([]MaterialRef{oldRef}))
	detail, e := rt.Detail("i", "s")
	must(e)
	var found bool
	for _, output := range detail["outputs"].([]Output) {
		if output.OutputID == "history" {
			found = output.StructuredData != nil && len(output.Materials) == 0
		}
	}
	if !found {
		t.Fatal("structured output missing from detail")
	}
	encoded, err := json.Marshal(Output{StructuredData: &Values{}})
	must(err)
	var response map[string]any
	must(json.Unmarshal(encoded, &response))
	if response["structuredData"] == nil {
		t.Fatal("empty JSON object omitted from response")
	}
	if len(detail["reviewDocuments"].([]ReviewDocument)) != 1 {
		t.Fatal("JSON leaked into documents")
	}
	bad := []DocumentResult{{OutputID: "doc", Type: "MARKDOWN", Content: "should not persist"}, {OutputID: "history", Type: "JSON", Data: json.RawMessage(`{"requirements":"wrong"}`)}}
	if project("bad", 3, bad) != "FAILED" {
		t.Fatal("invalid JSON accepted")
	}
	var doc Output
	must(db.First(&doc, "id=?", "doc").Error)
	if len(doc.Materials) != 1 {
		t.Fatal("invalid batch partially saved")
	}
}
