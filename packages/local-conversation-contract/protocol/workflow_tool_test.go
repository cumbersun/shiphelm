package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkflowToolDispatchBackwardCompatibility(t *testing.T) {
	var legacy RunDispatchPayload
	if json.Unmarshal([]byte(`{"dispatch_version":1,"provider":"codex"}`), &legacy) != nil || legacy.WorkflowArtifacts {
		t.Fatal("legacy requires tools")
	}
	raw, _ := json.Marshal(legacy)
	if strings.Contains(string(raw), "workflow_artifacts") {
		t.Fatal("legacy shape changed")
	}
	legacy.WorkflowArtifacts = true
	raw, _ = json.Marshal(legacy)
	var current RunDispatchPayload
	if json.Unmarshal(raw, &current) != nil || !current.WorkflowArtifacts {
		t.Fatal(string(raw))
	}
}
