package workflowexecution

import (
	"encoding/json"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"strings"
	"testing"
)

func TestConfirmedSelectionUpdatesNextInput(t *testing.T) {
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
	must(db.AutoMigrate(&Instance{}, &Step{}, &Output{}))
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN","usage":"REFERENCE"},{"id":"history","name":"历史需求","type":"JSON","jsonSchema":{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object"}}}}}]},{"id":"b","type":"agent","outputs":[{"id":"next","type":"MARKDOWN"}]}],"edges":[{"source":"a","target":"b"}]}`)
	i := Instance{ID: "i", WorkItemID: "task", Status: "ACTIVE"}
	must(db.Create(&i).Error)
	s := Step{ID: "a", InstanceID: "i", NodeKey: "a", StepOrder: 1, Status: "CONFIRMED", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1}}
	must(db.Create(&s).Error)
	ref := MaterialRef{OutputRecordID: "out", MaterialID: "file", ContentVersion: "v1"}
	next := Step{ID: "b", InstanceID: "i", NodeKey: "b", StepOrder: 2, Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1, UpstreamMaterials: []MaterialRef{ref}}}
	must(db.Create(&next).Error)
	out := Output{ID: "out", StepID: "a", OutputID: "doc", InputRevision: 1, MaterialVersion: 1, Materials: []DocumentMaterial{{MaterialRef: ref, SourceType: "RUN_INLINE"}}}
	must(db.Create(&out).Error)
	rt := Runtime{DB: db, TaskID: "task", Publication: Publication{Graph: graph}}
	selectMaterial := func(req SelectDocumentRequest) error {
		return db.Transaction(func(tx *gorm.DB) error {
			copy := rt
			copy.DB = tx
			_, err := copy.SelectDocument("i", "a", req)
			return err
		})
	}
	req := SelectDocumentRequest{OutputRecordID: "out", MaterialID: "file", ExpectedInputRevision: 1, ExpectedMaterialVersion: 1, Selected: false}
	must(selectMaterial(req))
	must(db.First(&next, "id=?", "b").Error)
	if len(next.InputSnapshot.UpstreamMaterials) != 0 {
		t.Fatal("excluded file remains in next input")
	}
	req.Selected = true
	req.ExpectedMaterialVersion = 2
	must(selectMaterial(req))
	must(db.First(&next, "id=?", "b").Error)
	if len(next.InputSnapshot.UpstreamMaterials) != 1 {
		t.Fatal("restored file missing")
	}
	if next.InputRevision != 1 || next.Status != "READY" {
		t.Fatal("selection changed downstream execution state")
	}
	run := "run"
	structured := Output{ID: "history", StepID: "a", OutputID: "history", InputRevision: 1, MaterialVersion: 1, SourceRunID: &run, DraftValues: Values{"display": map[string]any{"mode": "LIST", "listField": "rows", "titleField": "title"}, "rows": []any{map[string]any{"title": "one"}, map[string]any{"title": "two"}}}}
	must(db.Create(&structured).Error)
	entryReq := SelectDocumentRequest{OutputRecordID: "history", MaterialID: "history:entry:run:0", ExpectedInputRevision: 1, ExpectedMaterialVersion: 1, Selected: false}
	must(selectMaterial(entryReq))
	must(db.First(&next, "id=?", "b").Error)
	if len(next.InputSnapshot.UpstreamMaterials) != 2 || next.InputSnapshot.UpstreamMaterials[1].MaterialID != "history:entry:run:1" {
		t.Fatal("individual history exclusion not propagated", next.InputSnapshot.UpstreamMaterials)
	}
	entryReq.Selected = true
	entryReq.ExpectedMaterialVersion = 2
	must(selectMaterial(entryReq))
	must(db.First(&next, "id=?", "b").Error)
	if len(next.InputSnapshot.UpstreamMaterials) != 3 {
		t.Fatal("history entry not restored")
	}
	must(db.Model(&next).Update("status", "CONFIRMED").Error)
	must(db.Model(&i).Update("status", "COMPLETED").Error)
	entryReq.Selected = false
	entryReq.ExpectedMaterialVersion = 3
	must(selectMaterial(entryReq))
	must(db.First(&next, "id=?", "b").Error)
	if len(next.InputSnapshot.UpstreamMaterials) != 3 {
		t.Fatal("confirmed input snapshot was rewritten")
	}
	req.ExpectedMaterialVersion = 1
	if selectMaterial(req) == nil {
		t.Fatal("stale version accepted")
	}
	rt.Publication.Graph = json.RawMessage(strings.Replace(string(graph), `"id":"doc","type":"MARKDOWN","usage":"REFERENCE"`, `"id":"doc","type":"MARKDOWN"`, 1))
	req.ExpectedMaterialVersion = 3
	req.Selected = false
	if selectMaterial(req) == nil {
		t.Fatal("deliverable exclusion accepted")
	}
	next.Status = "READY"
	next.InputSnapshot.UpstreamMaterials = nil
	out.Materials = []DocumentMaterial{{MaterialRef: ref, ExcludedFromNext: true}}
	must(db.Save(&out).Error)
	carried, err := rt.InputMaterials("i", &next)
	must(err)
	if len(carried) != 2 || carried[0] != ref || carried[1].MaterialID != "history:entry:run:1" {
		t.Fatal("legacy excluded deliverable missing", carried)
	}
	must(db.Model(&i).Update("status", "SUPERSEDED").Error)
	req.ExpectedMaterialVersion = 3
	if selectMaterial(req) == nil {
		t.Fatal("historical instance is writable")
	}
}
