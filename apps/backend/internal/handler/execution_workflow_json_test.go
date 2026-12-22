package handler

import (
	"encoding/json"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"strings"
	"testing"
)

func TestWorkflowJSONPrompt(t *testing.T) {
	var node we.Node
	if err := json.Unmarshal([]byte(`{"outputs":[{"id":"history","type":"JSON","jsonSchema":{"type":"object","properties":{"requirements":{"type":"array"}}}}]}`), &node); err != nil {
		t.Fatal(err)
	}
	prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "检索")
	if !strings.Contains(prompt, `"data":`) || !strings.Contains(prompt, `"jsonSchema":`) || strings.Contains(prompt, `"content":`) {
		t.Fatal(prompt)
	}
}

func TestWorkflowJSONPromptIsBusinessNeutral(t *testing.T) {
	node := we.Node{Outputs: []we.OutputDeclaration{{ID: "result", Type: "JSON"}}}
	prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "生成结果")
	for _, business := range []string{"requirements", "Codriver", "BASE_URL", "requirementId", "历史需求", "spaceId"} {
		if strings.Contains(prompt, business) {
			t.Fatalf("generic prompt contains %s", business)
		}
	}
	node.Outputs[0].Instructions = "按配置 BASE_URL 拼接业务链接"
	prompt = workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "生成结果")
	if !strings.Contains(prompt, node.Outputs[0].Instructions) {
		t.Fatal("output instructions must remain intact")
	}
}
