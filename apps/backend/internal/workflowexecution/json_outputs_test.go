package workflowexecution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONOutputGraphAndResult(t *testing.T) {
	raw := `{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"history","name":"历史需求","type":"JSON","delivery":"INLINE","presentation":"STRUCTURED","jsonSchema":{"type":"object","required":["requirements"],"properties":{"requirements":{"type":"array","items":{"type":"object","required":["title","url"],"properties":{"title":{"type":"string"},"url":{"type":"string"}}}}}}},{"id":"docs","type":"FILE"}]}],"edges":[]}`
	nodes, err := ParseGraph(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(data string) string {
		return "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"history","type":"JSON",` + data + `}]}` + "\n```"
	}
	for _, data := range []string{`"data":{"requirements":[]}`, `"data":{"requirements":[{"title":"历史需求","url":"https://codriver.example/requirements/1"}]}`} {
		if _, status := ParseDocumentResult(wrap(data), "i", "s", 1, nodes[0].Outputs); status != "SUCCEEDED" {
			t.Fatal(status, data)
		}
	}
	for _, data := range []string{`"data":null`, `"data":[]`, `"data":{}`, `"data":{"requirements":[{"title":"缺少链接"}]}`, `"content":"{}"`, `"data":{"requirements":[]},"content":"正文"`, `"data":{"requirements":[]},"materials":[{}]`} {
		if _, status := ParseDocumentResult(wrap(data), "i", "s", 1, nodes[0].Outputs); status != "FAILED" {
			t.Fatal("accepted invalid JSON", data)
		}
	}
	for _, bad := range []string{strings.Replace(raw, `"INLINE"`, `"MATERIALS"`, 1), strings.Replace(raw, `"STRUCTURED"`, `"CONTEXT_LIST"`, 1)} {
		if _, err := ParseGraph(json.RawMessage(bad)); err == nil {
			t.Fatal("unsupported delivery accepted")
		}
	}
}

func TestJSONOutputFailureExplainsDataContract(t *testing.T) {
	text := "```workflow-result\n" + `{"outputs":[{"outputId":"history","materials":[{}]}]}` + "\n```"
	reason := DocumentResultFailureReason(text, []OutputDeclaration{{ID: "history", Type: "JSON"}})
	if !strings.Contains(reason, "data") || !strings.Contains(reason, "Schema") || strings.Contains(reason, "content 中返回正文") {
		t.Fatal(reason)
	}
}
