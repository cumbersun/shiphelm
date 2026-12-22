package workflowexecution

import (
	"encoding/json"
	"testing"
)

func TestStructuredProjectionReplacesAndDoesNotReplay(t *testing.T) {
	out := Output{DraftValues: Values{"old": "remove"}}
	doc := DocumentResult{Data: json.RawMessage(`{"requirements":[]}`)}
	if !projectStructuredOutput(&out, doc, "new", 2) || out.DraftValues["old"] != nil {
		t.Fatal(out)
	}
	out.SourceRunID = new(string)
	*out.SourceRunID = "new"
	out.SourceRequestSequence = 2
	if projectStructuredOutput(&out, doc, "new", 2) || projectStructuredOutput(&out, doc, "old", 1) {
		t.Fatal("replay changed output")
	}
	if len(out.Materials) != 0 {
		t.Fatal("JSON became a document")
	}
}
