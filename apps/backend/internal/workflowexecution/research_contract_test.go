// Competitive research nodes reuse FILE outputs without creating conversations.
// @owner Codrive
package workflowexecution

import (
	"encoding/json"
	"testing"
)

func TestResearchNodeContract(t *testing.T) {
	graph := json.RawMessage(`{"nodes":[{"id":"research","type":"competitive-research","outputs":[{"id":"report","type":"FILE","name":"竞品报告","required":true},{"id":"evidence-images","type":"FILE","name":"证据图片","required":true}],"stepGate":{"mode":"USER_CONFIRM","action":"CONFIRM_OUTPUTS"}}],"edges":[]}`)
	nodes, err := ParseGraph(graph)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("nodes=%v err=%v", nodes, err)
	}
	var g Graph
	if err = json.Unmarshal(graph, &g); err != nil {
		t.Fatal(err)
	}
	g.Nodes[0].Outputs[1].Type = "TEXT"
	bad, _ := json.Marshal(g)
	if _, err = ParseGraph(bad); err == nil {
		t.Fatal("research accepted non-FILE output")
	}
	g.Nodes[0].Outputs = g.Nodes[0].Outputs[:1]
	bad, _ = json.Marshal(g)
	if _, err = ParseGraph(bad); err == nil {
		t.Fatal("research accepted missing evidence output")
	}
}
