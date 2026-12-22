package workflowexecution

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestJSONDeliveryPublishAndRevoke(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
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
	must(db.AutoMigrate(&Instance{}, &Step{}, &Output{}, &Confirmation{}))
	must(db.Exec(`CREATE TABLE local_conversations(id text,workflow_step_id text,work_item_id text)`).Error)
	must(db.Exec(`CREATE TABLE local_conversation_runs(id text,conversation_id text,final_text text,workflow_input_revision integer,status text)`).Error)
	must(db.Create(&Instance{ID: "i", WorkItemID: "task", Status: "ACTIVE"}).Error)
	must(db.Create(&Step{ID: "s", InstanceID: "i", NodeKey: "a", StepOrder: 1, Status: "READY", InputRevision: 1}).Error)
	run := "run"
	data := json.RawMessage(`{"value":"ok"}`)
	out := Output{ID: "out", StepID: "s", OutputID: "json", InputRevision: 1, SourceRunID: &run, DraftValues: Values{"value": "ok"}, DraftVersion: 1}
	must(db.Create(&out).Error)
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"json","name":"结果","type":"JSON","usage":"DELIVERABLE","jsonSchema":{"type":"object","properties":{"value":{"type":"string"}}}}]}],"edges":[]}`)
	result, _ := json.Marshal(map[string]any{"schemaVersion": 1, "instanceId": "i", "stepId": "s", "inputRevision": 1, "outputs": []DocumentResult{{OutputID: "json", Type: "JSON", Data: data}}})
	must(db.Exec(`INSERT INTO local_conversations VALUES ('c','s','task')`).Error)
	must(db.Exec(`INSERT INTO local_conversation_runs VALUES ('run','c',?,1,'completed')`, "```workflow-result\n"+string(result)+"\n```").Error)
	artifact := "11111111-1111-4111-8111-111111111111"
	deleted := ""
	rt := Runtime{DB: db, TaskID: "task", Publication: Publication{Graph: graph}, ResolveManualArtifact: func(id string) (ManualArtifact, error) {
		return ManualArtifact{ID: id, Kind: "FILE", Checksum: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}, nil
	}, DeletePublishedArtifact: func(id string) error { deleted = id; return nil }}
	docs, err := rt.ReviewDocuments("i", "s")
	must(err)
	if len(finalDeliveryDocuments(docs)) != 1 || docs[0].Type != "JSON" {
		t.Fatal(docs)
	}
	_, err = rt.PublishBrowserDocument("i", "s", PublishBrowserDocumentRequest{MaterialRef: docs[0].MaterialRef, ArtifactID: artifact})
	must(err)
	docs, err = rt.ReviewDocuments("i", "s")
	must(err)
	if len(docs) != 1 || docs[0].PublishedArtifactID != artifact {
		t.Fatal(docs)
	}
	_, err = rt.RevokePublication("i", "s", RevokePublicationRequest{MaterialRef: docs[0].MaterialRef, ArtifactID: artifact})
	must(err)
	docs, err = rt.ReviewDocuments("i", "s")
	must(err)
	if deleted != artifact || docs[0].PublishedArtifactID != "" {
		t.Fatal("revocation not reflected")
	}
}
