package workflowexecution

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"testing"
)

func TestDocumentClassificationSurvivesConfigRoundTrip(t *testing.T) {
	for _, value := range []string{"true", "false"} {
		raw := []byte(`{"mode":"USER_CONFIRM","actionLabel":"继续","classifyDocuments":` + value + `}`)
		for _, target := range []any{&Gate{}, &workflowoutput.StepGate{}} {
			if err := json.Unmarshal(raw, target); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(target)
			if err != nil {
				t.Fatal(err)
			}
			var result map[string]any
			if err := json.Unmarshal(encoded, &result); err != nil {
				t.Fatal(err)
			}
			if result["classifyDocuments"] != (value == "true") {
				t.Fatalf("classification lost: %s", encoded)
			}
		}
	}
}
