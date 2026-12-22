package workflowoutput

import (
	"encoding/json"
	"testing"
)

func TestIndependentOutputsOfSameFormat(t *testing.T) {
	rows := []Declaration{{ID: "prd", Type: "MARKDOWN", Name: "PRD", Required: true}, {ID: "notes", Type: "MARKDOWN", Name: "协作说明", Required: false}}
	if err := ValidateDeclarations(rows, true); err != nil {
		t.Fatal(err)
	}
	content := "# PRD"
	if _, err := ValidateResults(rows, []Result{{OutputID: "prd", Type: "MARKDOWN", Content: &content}}, nil); err != nil {
		t.Fatal(err)
	}
	rows[1].ID = "prd"
	if ValidateDeclarations(rows, true) == nil {
		t.Fatal("duplicate IDs accepted")
	}
}
func TestUnknownBusinessActionRejected(t *testing.T) {
	var gate StepGate
	json.Unmarshal([]byte(`{"mode":"USER_CONFIRM","actionLabel":"完成","action":"APPROVE_REVIEW"}`), &gate)
	if ValidateStepGate(&gate, true) == nil {
		t.Fatal("unknown business action accepted")
	}
}

func TestContextConfigurationRequiresMetadataButAllowsPendingRead(t *testing.T) {
	declaration := Declaration{ID: "context", Type: "JSON", Name: "上下文", Required: true, Delivery: "MATERIALS", Presentation: "CONTEXT_LIST", ContextConfig: &ContextConfig{Categories: []string{"BUSINESS_RULE"}, RequireReason: true, AllowExclude: true, RequireVerifiedForCitation: true}}
	content := "# 待读取内容"
	material := Material{ArtifactID: "ref", Version: 1, Name: "规则", Type: "MARKDOWN", Source: "CONTEXT", Content: &content, Category: "BUSINESS_RULE", Reason: "相关规则", VerificationStatus: "PENDING"}
	if _, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "context", Type: "JSON", Materials: []Material{material}}}, nil); err != nil {
		t.Fatal(err)
	}
	material.Reason = ""
	if _, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "context", Type: "JSON", Materials: []Material{material}}}, nil); err == nil {
		t.Fatal("missing retrieval reason accepted")
	}
	declaration.Presentation = "REVIEW_MATERIALS"
	if ValidateDeclarations([]Declaration{declaration}, true) == nil {
		t.Fatal("context rules accepted on review view")
	}
}
