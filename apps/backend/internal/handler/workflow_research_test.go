// Research nodes must survive draft validation and publication without AI configuration.
// @owner Codrive
package handler

import (
	"encoding/json"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"testing"
)

func TestResearchStepViewDoesNotOfferAIConversation(t *testing.T) {
	view := we.Values{"config": we.Node{Type: "competitive-research"}, "readOnly": false, "step": &we.Step{Status: "READY"}}
	if !researchStepView(view) || view["aiAvailable"] != false {
		t.Fatal("research step must bypass AI enrichment")
	}
	if view["readOnly"] != false || view["step"].(*we.Step).Status != "READY" {
		t.Fatal("research view changed workflow state")
	}
	if researchStepView(we.Values{"config": we.Node{Type: "agent"}}) {
		t.Fatal("ordinary step bypassed AI enrichment")
	}
}

func TestPublishCompetitiveResearchNode(t *testing.T) {
	var graph workflowGraphDTO
	if err := json.Unmarshal([]byte(`{"schemaVersion":2,"nodes":[{"id":"research","name":"竞品调研","type":"competitive-research","outputTypes":["FILE"],"outputs":[{"id":"report","type":"FILE","name":"竞品报告","required":true},{"id":"evidence-images","type":"FILE","name":"证据图片","required":true}],"stepGate":{"mode":"USER_CONFIRM","action":"CONFIRM_OUTPUTS","actionLabel":"确认产物"}}],"edges":[]}`), &graph); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkflowPublishGraph(graph); err != nil {
		t.Fatal(err)
	}
	graph.Nodes[0].Outputs[0].ID = "changed-report"
	if err := validateWorkflowPublishGraph(graph); err == nil {
		t.Fatal("unstable research output IDs accepted")
	}
}
