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
	"strings"
	"testing"
)

func TestArtifactToolPostgres(t *testing.T) {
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
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261019_workflow_documents.sql", "add_local_conversation_artifacts.sql", "add_local_artifact_deleted_at.sql", "20261023_workflow_restart_latest.sql", "20261027_workflow_document_repair.sql", "20261027_workflow_artifact_tool.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	user, task, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","name":"方案","type":"MARKDOWN","required":true,"delivery":"MATERIALS"},{"id":"notes","name":"参考","type":"TEXT","required":true},{"id":"data","name":"任意结构","type":"JSON","jsonSchema":{"type":"object","required":["answer"],"properties":{"answer":{"type":"string"}}}}]},{"id":"b","type":"agent","outputs":[{"id":"html","name":"原型","type":"HTML"}]}],"edges":[{"source":"a","target":"b"}]}`)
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

	gateway := uuid.NewString()
	must(db.Exec("INSERT INTO local_gateway_devices(id) VALUES (?)", gateway).Error)
	conv := uuid.NewString()
	must(db.Exec("INSERT INTO local_conversations(id,workflow_step_id,work_item_id,user_id,gateway_id) VALUES (?,?,?,?,?)", conv, a.ID, task, user, gateway).Error)

	run := uuid.NewString()
	must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,user_id,gateway_id,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,?,?,'running','','PENDING',1,1)", run, conv, user, gateway).Error)
	call := func(raw string) ArtifactToolReceipt {
		t.Helper()
		receipt, err := RegisterArtifact(context.Background(), db, run, gateway, user, json.RawMessage(raw))
		must(err)
		return receipt
	}
	good := `{"outputId":"prd","type":"FILE","materials":[{"title":"参考","url":"https://example.com/item"},{"title":"文件","localFileRef":{"relativePath":"docs/report.md","evidence":{"kind":"reply_link"}}}]}`
	must(db.Exec("UPDATE local_conversation_runs SET workspace_ref='workspace' WHERE id=?", run).Error)
	if _, err := RegisterArtifact(context.Background(), db, run, uuid.NewString(), user, json.RawMessage(good)); err == nil {
		t.Fatal("cross device accepted")
	}
	// Existing empty-document confirmation gate must still reject an empty step.
	materialVersions := versions()
	err = transact(func(r *Runtime) error {
		_, e := r.ConfirmDocuments(inst.ID, a.ID, ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, MaterialVersions: materialVersions})
		return e
	})
	if err == nil {
		t.Fatal("empty document gate bypassed")
	}
	if _, err := RegisterArtifact(context.Background(), db, run, gateway, uuid.NewString(), json.RawMessage(good)); err == nil {
		t.Fatal("cross user accepted")
	}
	must(db.Exec("UPDATE local_conversation_runs SET workflow_input_revision=2 WHERE id=?", run).Error)
	if _, err := RegisterArtifact(context.Background(), db, run, gateway, user, json.RawMessage(good)); !errors.Is(err, ErrArtifactToolUnavailable) {
		t.Fatal("stale revision accepted", err)
	}
	must(db.Exec("UPDATE local_conversation_runs SET workflow_input_revision=1 WHERE id=?", run).Error)
	good = strings.Replace(good, "参考", strings.Repeat(string(rune(96)), 3)+"workflow-result", 1)
	bad := call(`{"outputId":"prd","type":"FILE","error":"missing"}`)
	if bad.Saved || bad.RemainingRepairs != 2 || !strings.Contains(bad.Message, "error") {
		t.Fatal(bad)
	}
	invalidJSON := call(`{"outputId":"data","type":"JSON","data":{}}`)
	if invalidJSON.Saved || invalidJSON.RemainingRepairs != 2 {
		t.Fatal(invalidJSON)
	}
	jsonReceipt := call(`{"outputId":"data","type":"JSON","data":{"answer":"\u0060\u0060\u0060workflow-result"}}`)
	if !jsonReceipt.Saved {
		t.Fatal(jsonReceipt)
	}
	saved := call(good)
	if !saved.Saved || len(saved.Materials) != 2 {
		t.Fatal(saved)
	}
	if saved.Materials[1].GatewayID != gateway || saved.Materials[1].WorkspaceRef != "workspace" {
		t.Fatal("file source not bound", saved)
	}
	// Tool-created files must be associable before the Run finishes.
	must(db.Exec("UPDATE local_conversations SET requirement_id=? WHERE id=?", uuid.NewString(), conv).Error)
	must(transact(func(r *Runtime) error {
		_, e := r.RegisterDocument(inst.ID, a.ID, RegisterDocumentRequest{MaterialRef: saved.Materials[1].MaterialRef, ExpectedInputRevision: 1, Root: "/project"})
		return e
	}))
	var reordered map[string]any
	must(json.Unmarshal([]byte(good), &reordered))
	replayJSON, _ := json.Marshal(reordered)
	replay := call(string(replayJSON))
	if !replay.Saved || replay.Materials[0].MaterialID != saved.Materials[0].MaterialID {
		t.Fatal("not idempotent", replay)
	}
	changed := call(strings.Replace(good, "/item", "/changed", 1))
	if changed.Saved {
		t.Fatal("overwrote successful output")
	}
	for attempt := 0; attempt < 3; attempt++ {
		failed := call(`{"outputId":"notes","type":"FILE","content":"wrong"}`)
		if failed.Saved || failed.RemainingRepairs != 2-attempt {
			t.Fatal(failed)
		}
	}
	exhausted := call(`{"outputId":"notes","type":"FILE","materials":[]}`)
	if exhausted.Saved || !strings.Contains(exhausted.Message, "上限") {
		t.Fatal(exhausted)
	}
	var projection DocumentProjection
	must(db.Where("id=?", run).First(&projection).Error)
	if len(projection.SavedOutputIDs) != 2 || len(projection.Issues) != 1 || projection.RepairState != "NONE" {
		t.Fatal("wrong partial receipt", projection)
	}
	outputs := getOutputs()
	if len(outputs[2].Materials) != 2 {
		t.Fatal("saved sibling lost", outputs)
	}
	must(db.Exec("UPDATE local_conversation_runs SET status='completed',final_text=? WHERE id=?", fmt.Sprintf("```workflow-result\n%s\n```", good), run).Error)
	must(ProjectCompletedRuns(context.Background(), db))
	if len(getOutputs()[2].Materials) != 2 {
		t.Fatal("legacy parser duplicated tool result")
	}
	legacy := uuid.NewString()
	must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,user_id,gateway_id,status,final_text,workflow_projection_status,workflow_input_revision,workflow_request_sequence) VALUES (?,?,?,?,'completed',?,'PENDING',1,2)", legacy, conv, user, gateway, fmt.Sprintf("```workflow-result\n%s\n```", good)).Error)
	must(ProjectCompletedRuns(context.Background(), db))
	var legacyStatus string
	must(db.Table("local_conversation_runs").Where("id=?", legacy).Pluck("workflow_projection_status", &legacyStatus).Error)
	if legacyStatus != "FAILED" || len(getOutputs()[2].Materials) != 2 {
		t.Fatal("legacy reply registered or lost history", legacyStatus)
	}
	if _, err := RegisterArtifact(context.Background(), db, run, gateway, user, json.RawMessage(good)); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("terminal run accepted", err)
	}
}
