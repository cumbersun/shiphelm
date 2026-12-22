package handler

import (
	"errors"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestWorkflowMaterialFiles(t *testing.T) {
	docs := types.LifecycleRequirementDocuments{{Cards: []types.LifecycleRequirementDocumentCard{{Files: []types.LifecycleDocumentOutput{{ArtifactID: "sheet", Name: "cases.xlsx", Format: "xlsx", SizeBytes: 500000}, {DocumentID: "doc", Name: "PRD", Body: "saved content"}}}}}}
	calls := 0
	download := func(id string) (string, error) {
		calls++
		if id != "sheet" {
			t.Fatal(id)
		}
		return "https://files.example.test/cases.xlsx", nil
	}
	rows, e := workflowRequirementMaterials(docs, "", download)
	if e != nil || len(rows) != 2 || rows[0].Unavailable != "" || calls != 0 {
		t.Fatalf("list must not fetch bodies: %+v %v", rows, e)
	}
	rows, e = workflowRequirementMaterials(docs, "artifact:sheet", download)
	if e != nil || !strings.Contains(rows[0].Content, "https://files.example.test/cases.xlsx") || calls != 1 {
		t.Fatal(rows, e)
	}
	rows, e = workflowRequirementMaterials(docs, "document:doc", download)
	if e != nil || rows[1].Content != "saved content" || calls != 1 {
		t.Fatal(rows, e)
	}
	_, e = workflowRequirementMaterials(docs, "artifact:sheet", func(string) (string, error) { return "", errors.New("denied") })
	if e == nil {
		t.Fatal("permission failure ignored")
	}
	rows, e = workflowRequirementMaterials(docs, "artifact:outside", download)
	if e != nil || calls != 1 {
		t.Fatal("fetched material outside requirement", e)
	}
	direct, _ := requirementMaterials(docs, "", nil)
	if direct[0].Unavailable == "" {
		t.Fatal("changed direct-chat constraints")
	}
}
