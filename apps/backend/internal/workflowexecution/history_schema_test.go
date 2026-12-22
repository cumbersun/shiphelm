package workflowexecution

import (
	"encoding/json"
	"os"
	"testing"
)

func TestHistoryRequirementsPublishedSchema(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/api/examples/workflow-history-requirements.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile("../../../../docs/api/examples/workflow-history-requirements.result.json")
	if err != nil {
		t.Fatal(err)
	}
	decl := OutputDeclaration{ID: "history", Type: "JSON", Delivery: "INLINE", Presentation: "STRUCTURED", JSONSchema: raw}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"empty result", func(data map[string]any) {}, "SUCCEEDED"},
		{"linked result", func(data map[string]any) {
			data["requirements"] = []any{map[string]any{"title": "需求", "requirementId": "", "url": "https://example.com/requirement", "contextNote": "流程", "reference": "原文"}}
		}, "SUCCEEDED"},
		{"missing description", func(data map[string]any) { delete(data, "display") }, "FAILED"},
		{"wrong presentation", func(data map[string]any) { data["display"].(map[string]any)["mode"] = "HTML" }, "FAILED"},
		{"raw switch changed", func(data map[string]any) { data["display"].(map[string]any)["showRaw"] = true }, "FAILED"},
		{"unsafe descriptor extension", func(data map[string]any) { data["display"].(map[string]any)["html"] = "<script>alert(1)</script>" }, "FAILED"},
		{"missing list", func(data map[string]any) { delete(data, "requirements") }, "FAILED"},
		{"wrong list", func(data map[string]any) { data["requirements"] = "none" }, "FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data map[string]any
			if err := json.Unmarshal(example, &data); err != nil {
				t.Fatal(err)
			}
			tc.change(data)
			encoded, _ := json.Marshal(data)
			reply := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"history","type":"JSON","data":` + string(encoded) + `}]}` + "\n```"
			if _, status := ParseDocumentResult(reply, "i", "s", 1, []OutputDeclaration{decl}); status != tc.want {
				t.Fatalf("got %s want %s", status, tc.want)
			}
		})
	}
	graph, _ := json.Marshal(map[string]any{"nodes": []Node{{ID: "a", Type: "agent", Outputs: []OutputDeclaration{decl}}}, "edges": []any{}})
	if _, err := ParseGraph(graph); err != nil {
		t.Fatal(err)
	}
}
