package workflowexecution

import (
	"encoding/json"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestAutomaticFormRefreshPreservesProtectedAndDirtyFields(t *testing.T) {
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
	must(db.Create(&Instance{ID: "i", WorkItemID: "task", Status: "ACTIVE"}).Error)
	must(db.Create(&Step{ID: "s", InstanceID: "i", NodeKey: "a", Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1}}).Error)
	must(db.Create(&Output{ID: "o", StepID: "s", OutputID: "form", InputRevision: 1, DraftVersion: 1,
		BaseValues:  Values{"title": "old", "description": "old", "priority": "P2"},
		DraftValues: Values{"title": "old", "description": "old", "priority": "P1"}}).Error)
	rt := Runtime{DB: db, TaskID: "task", Publication: Publication{Graph: json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"},{"key":"description"},{"key":"priority"}]}}],"edges":[]}`)},
		ReadValues: func() (Values, error) {
			return Values{"title": "external", "description": "external", "priority": "P0"}, nil
		},
		WriteValues: func(Values) error { t.Fatal("sync must not write requirement"); return nil }}
	nodes, err := ParseGraph(rt.Publication.Graph)
	must(err)
	fields, err := ResolveFields(nodes[0].OutputSchema)
	must(err)
	must(db.Model(&Step{}).Where("id=?", "s").Updates(&Step{InputSnapshot: Snapshot{InitializedRevision: 1, ResolvedFormSchema: fields}}).Error)
	view, err := rt.Detail("i", "s")
	must(err)
	if view["currentFormValues"].(Values)["title"] != "external" {
		t.Fatal("latest requirement missing from detail")
	}
	var req RefreshRequest
	must(json.Unmarshal([]byte(`{"expectedInputRevision":1,"expectedDraftVersion":1,"automatic":true,"protectedFields":["title"]}`), &req))
	_, err = rt.Refresh("i", "s", req)
	must(err)
	var out Output
	must(db.First(&out, "id=?", "o").Error)
	if out.DraftValues["title"] != "old" || out.BaseValues["title"] != "old" || out.DraftValues["description"] != "external" || out.BaseValues["description"] != "external" || out.DraftValues["priority"] != "P1" || out.BaseValues["priority"] != "P2" {
		t.Fatalf("unsafe sync: %+v", out)
	}
	if _, err = rt.Refresh("i", "s", req); err == nil {
		t.Fatal("stale sync version accepted")
	}
	req.ExpectedDraftVersion = out.DraftVersion
	_, err = rt.Refresh("i", "s", req)
	must(err)
	var unchanged Output
	must(db.First(&unchanged, "id=?", "o").Error)
	if unchanged.DraftVersion != out.DraftVersion {
		t.Fatal("no-op sync bumped version")
	}
	must(db.Model(&Step{}).Where("id=?", "s").Update("status", "CONFIRMED").Error)
	view, err = rt.Detail("i", "s")
	must(err)
	if current, ok := view["currentFormValues"].(Values); ok && current != nil {
		t.Fatal("confirmed detail exposed live values")
	}
	if _, err = rt.Refresh("i", "s", req); err == nil {
		t.Fatal("confirmed snapshot was writable")
	}
}
