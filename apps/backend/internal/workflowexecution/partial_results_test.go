package workflowexecution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentResultsIsolateInvalidOutput(t *testing.T) {
	declarations := []OutputDeclaration{{ID: "doc", Name: "文档", Type: "FILE"}, {ID: "list", Name: "检索结果", Type: "JSON", JSONSchema: json.RawMessage(`{"type":"object","required":["items"],"properties":{"items":{"type":"array","items":{"type":"string"}}}}`)}}
	raw := `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"doc","type":"FILE","materials":[{"title":"a","localFileRef":{"relativePath":"a.md","evidence":{"kind":"reply_link"}}}]},{"outputId":"list","type":"JSON","data":{}}]}`
	got := ParseDocumentResults("```workflow-result\n"+raw+"\n```", "i", "s", 1, declarations)
	if len(got.Outputs) != 1 || got.Outputs[0].OutputID != "doc" || len(got.Issues) != 1 || got.Issues[0].OutputID != "list" || !strings.Contains(got.Issues[0].Message, "data.items") {
		t.Fatalf("%+v", got)
	}
	bad := ParseDocumentResults("```workflow-result\n"+strings.Replace(raw, `"instanceId":"i"`, `"instanceId":"other"`, 1)+"\n```", "i", "s", 1, declarations)
	if len(bad.Outputs) != 0 || len(bad.Issues) != 1 || bad.Issues[0].Repairable {
		t.Fatal("scope mismatch salvage", bad)
	}
}
func TestDocumentResultsRejectDuplicateAndUnknownOutputs(t *testing.T) {
	for _, outputs := range []string{`{"outputId":"a","type":"JSON","data":{}},{"outputId":"a","type":"JSON","data":{}}`, `{"outputId":"other","type":"JSON","data":{}}`} {
		got := ParseDocumentResults("```workflow-result\n"+`{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[`+outputs+"]}\n```", "i", "s", 1, []OutputDeclaration{{ID: "a", Type: "JSON", JSONSchema: json.RawMessage(`{"type":"object"}`)}})
		if len(got.Outputs) != 0 || len(got.Issues) == 0 {
			t.Fatal(got)
		}
	}
}

func TestDocumentResultsFileErrorDoesNotDiscardJSON(t *testing.T) {
	declarations := []OutputDeclaration{{ID: "file", Type: "FILE"}, {ID: "data", Type: "JSON", JSONSchema: json.RawMessage(`{"type":"object"}`)}}
	for _, ref := range []string{`"a.md"`, `{"relativePath":"/absolute/a.md","evidence":{"kind":"reply_link"}}`, `{"relativePath":"../a.md","evidence":{"kind":"reply_link"}}`} {
		raw := `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"file","type":"FILE","materials":[{"title":"a","localFileRef":` + ref + `}]},{"outputId":"data","type":"JSON","data":{}}]}`
		got := ParseDocumentResults("```workflow-result\n"+raw+"\n```", "i", "s", 1, declarations)
		if len(got.Outputs) != 1 || got.Outputs[0].OutputID != "data" || len(got.Issues) != 1 || !strings.Contains(got.Issues[0].Message, "localFileRef") {
			t.Fatal(got)
		}
	}
	if got := ParseDocumentResults("普通聊天", "i", "s", 1, declarations); !got.NoOutput || len(got.Issues) > 0 {
		t.Fatal("normal chat treated as failure", got)
	}
}
