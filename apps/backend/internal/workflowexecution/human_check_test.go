package workflowexecution

import (
	"encoding/json"
	"testing"
)

func TestHumanCheckGraph(t *testing.T) {
	raw := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN","required":true}]},{"id":"h","type":"human-check","name":"人工 Check","checkInstruction":"审查文件，并且上传","reviewer":"CURRENT_OWNER","outputType":"TEXT","timeout":"48H"}],"edges":[{"source":"a","target":"h"}]}`)
	nodes, err := ParseGraph(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || len(nodes[1].Outputs) != 0 {
		t.Fatal("human check must not synthesize required outputs")
	}
	for _, raw := range []string{
		`{"nodes":[{"id":"h","type":"human-check","reviewer":"OTHER"}]}`,
		`{"nodes":[{"id":"h","type":"human-check","stepGate":{"action":"COMPLETE_TASK"}},{"id":"a","type":"agent","outputs":[{"id":"doc","type":"MARKDOWN"}]}],"edges":[{"source":"h","target":"a"}]}`,
	} {
		if _, e := ParseGraph(json.RawMessage(raw)); e == nil {
			t.Fatal("invalid human check accepted")
		}
	}
}

func TestHumanCheckAtAnySerialPosition(t *testing.T) {
	for _, types := range [][]string{{"human-check", "agent"}, {"agent", "human-check", "agent"}, {"human-check", "human-check", "human-check"}} {
		nodes := []map[string]any{}
		edges := []map[string]string{}
		for i, typ := range types {
			id := string(rune('a' + i))
			n := map[string]any{"id": id, "type": typ}
			if typ == "agent" {
				n["outputs"] = []any{map[string]string{"id": "doc", "type": "FILE"}}
			}
			nodes = append(nodes, n)
			if i > 0 {
				edges = append(edges, map[string]string{"source": string(rune('a' + i - 1)), "target": id})
			}
		}
		raw, _ := json.Marshal(map[string]any{"nodes": nodes, "edges": edges})
		if _, err := ParseGraph(raw); err != nil {
			t.Fatalf("%v: %v", types, err)
		}
	}
}
