package workflowoutput

import (
	"encoding/json"
	"testing"
)

func TestFileResultAcceptsLocalFiles(t *testing.T) {
	var result Result
	if err := json.Unmarshal([]byte(`{"outputId":"docs","type":"FILE","materials":[{"title":"方案","localFileRef":{"relativePath":"docs/plan.md","evidence":{"kind":"reply_link"}}}]}`), &result); err != nil {
		t.Fatal(err)
	}
	if err := validateFileLinkResult(Declaration{ID: "docs", Type: "FILE"}, result); err != nil {
		t.Fatal(err)
	}
}
