package workflowexecution

import (
	"encoding/json"
	"errors"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestResearchTargetChecksWritableAndPrepared(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	db.AutoMigrate(&Instance{}, &Step{})
	db.Create(&Instance{ID: "i", WorkItemID: "w", Status: "ACTIVE", RoundNo: 1})
	db.Create(&Step{ID: "s", InstanceID: "i", NodeKey: "n", Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1}})
	r := Runtime{DB: db, TaskID: "w", ActorID: "u", CheckWritable: func() error { return nil }, Publication: Publication{Graph: json.RawMessage(`{"nodes":[{"id":"n","name":"竞品","type":"competitive-research","outputs":[{"id":"report","type":"FILE","required":true},{"id":"evidence-images","type":"FILE","required":true}]}],"edges":[]}`)}}
	if _, err := r.ResearchTarget("i", "s"); err != nil {
		t.Fatal(err)
	}
	r.CheckWritable = func() error { return errors.New("forbidden") }
	option, optionErr := r.ResearchTargetOption("i", "s")
	if optionErr != nil || option["canDeliver"] != false {
		t.Fatalf("readable node hidden by write restriction: %v", optionErr)
	}
	if _, err := r.ResearchTarget("i", "s"); err == nil {
		t.Fatal("permission bypass")
	}
	r.CheckWritable = func() error { return nil }
	db.Model(&Step{}).Where("id=?", "s").Update("input_revision", 2)
	if _, err := r.ResearchTarget("i", "s"); err == nil {
		t.Fatal("unprepared target accepted")
	}
}

func TestResearchTargetOptionKeepsOrdinaryAndLockedNodes(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	db.AutoMigrate(&Instance{}, &Step{})
	db.Create(&Instance{ID: "i", WorkItemID: "w", Status: "ACTIVE", RoundNo: 1})
	db.Create(&Step{ID: "s", InstanceID: "i", NodeKey: "n", Status: "LOCKED", InputRevision: 1})
	r := Runtime{DB: db, TaskID: "w", ActorID: "u", CheckWritable: func() error { return nil }, Publication: Publication{Graph: json.RawMessage(`{"nodes":[{"id":"n","name":"编写方案","type":"agent","outputs":[{"id":"report","type":"FILE","required":true}]}],"edges":[]}`)}}
	option, err := r.ResearchTargetOption("i", "s")
	if err != nil {
		t.Fatal(err)
	}
	if option["stepName"] != "编写方案" || option["canDeliver"] != false || option["restriction"] == "" {
		t.Fatal(option)
	}
	if _, err = r.ResearchTarget("i", "s"); err == nil {
		t.Fatal("selection must not bypass delivery validation")
	}
}
