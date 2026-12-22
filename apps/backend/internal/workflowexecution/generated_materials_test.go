package workflowexecution

import (
	"encoding/json"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Exercise the runtime boundary shared by node details, first sends, follow-up
// sends and queued-message validation. Manual uploads remain explicitly selectable.
func TestGeneratedMaterialsCarryAcrossNodes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&Step{}, &Output{}))
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"doc","type":"FILE"}]},{"id":"b","type":"agent","outputs":[{"id":"doc","type":"FILE"}]},{"id":"c","type":"agent","outputs":[{"id":"doc","type":"FILE"}]}],"edges":[{"source":"a","target":"b"},{"source":"b","target":"c"}]}`)
	a := Step{ID: "a", InstanceID: "i", NodeKey: "a", StepOrder: 1, Status: "CONFIRMED", InputRevision: 1}
	b := Step{ID: "b", InstanceID: "i", NodeKey: "b", StepOrder: 2, Status: "CONFIRMED", InputRevision: 1}
	c := Step{ID: "c", InstanceID: "i", NodeKey: "c", StepOrder: 3, Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1}}
	must(db.Create(&[]Step{a, b, c}).Error)
	material := func(id, source string) DocumentMaterial {
		return DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: "out-a", MaterialID: id, ContentVersion: "v1"}, SourceType: source}
	}
	generated := material("generated-local", "LOCAL_FILE")
	browser := material("manual-browser", "BROWSER_FILE")
	uploaded := material("manual-upload", "REQUIREMENT_ARTIFACT")
	legacyManual := material("legacy-manual", "LOCAL_FILE")
	legacyManual.ManualArtifact = &ManualArtifact{Kind: "FILE"}
	old := material("old", "LOCAL_FILE")
	old.SupersededBy = generated.MaterialID
	outA := Output{ID: "out-a", StepID: "a", OutputID: "doc", InputRevision: 1, Materials: []DocumentMaterial{generated, browser, uploaded, legacyManual, old}}
	inline := material("generated-inline", "RUN_INLINE")
	inline.OutputRecordID = "out-b"
	outB := Output{ID: "out-b", StepID: "b", OutputID: "doc", InputRevision: 1, Materials: []DocumentMaterial{inline}}
	must(db.Create(&outA).Error)
	must(db.Create(&outB).Error)
	rt := Runtime{DB: db, Publication: Publication{Graph: graph}}
	// Old initialized snapshots must not keep manual uploads mandatory.
	c.InputSnapshot.UpstreamMaterials = []MaterialRef{browser.MaterialRef, uploaded.MaterialRef, old.MaterialRef}
	refs, err := rt.InputMaterials("i", &c)
	must(err)
	if len(refs) != 2 || refs[0] != generated.MaterialRef || refs[1] != inline.MaterialRef {
		t.Fatalf("want both previous nodes' generated files only, got %+v", refs)
	}
	initial, err := rt.upstreamMaterials("i", 3)
	must(err)
	if len(initial) != 2 || initial[0] != generated.MaterialRef || initial[1] != inline.MaterialRef {
		t.Fatalf("initialization differs from send: %+v", initial)
	}
	// Removed outputs must not be resurrected by the old input snapshot.
	c.InputSnapshot.UpstreamMaterials = refs
	outA.Materials = nil
	must(db.Save(&outA).Error)
	refs, err = rt.InputMaterials("i", &c)
	must(err)
	if len(refs) != 1 || refs[0] != inline.MaterialRef {
		t.Fatalf("deleted output still inherited: %+v", refs)
	}
	// Already confirmed snapshots are historical facts, not rewritten.
	c.Status = "CONFIRMED"
	refs, err = rt.InputMaterials("i", &c)
	must(err)
	if len(refs) != 2 {
		t.Fatalf("confirmed snapshot changed: %+v", refs)
	}
}
