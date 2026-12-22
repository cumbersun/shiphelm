package openai_test

import (
	"slices"
	"testing"

	platformopenai "gateai_aicp/apps/data-platform/internal/platform/openai"
)

func TestAIContextSchemaRequiresAnalysisReason(t *testing.T) {
	schema := platformopenai.AIContextSchema()
	if !slices.Contains(schema["required"].([]string), "analysisReason") {
		t.Fatal("model output must require analysisReason, including empty signal results")
	}
	properties := schema["properties"].(map[string]any)
	reason, ok := properties["analysisReason"].(map[string]any)
	if !ok || reason["type"] != "string" {
		t.Fatalf("analysisReason must be a string: %#v", reason)
	}
}
