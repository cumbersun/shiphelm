package handler

import (
	"encoding/json"
	"testing"
)

func TestWorkflowSerialPublishBoundary(t *testing.T) {
	for _, raw := range []string{`{"nodes":[{"id":"a","type":"condition"}],"edges":[]}`, `{"nodes":[{"id":"a","type":"human-check","reviewer":"WORKFLOW_STARTER"}],"edges":[]}`} {
		var g workflowGraphDTO
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			t.Fatal(err)
		}
		if validateWorkflowExecutionScope(g) == nil {
			t.Fatal("unsupported runtime scope accepted")
		}
	}
	if err := validateWorkflowExecutionScope(workflowGraphDTO{}); err != nil {
		t.Fatal(err)
	}
}
