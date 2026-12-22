package workflowoutput

import (
	"encoding/json"
	"testing"
)

func TestOutputUsageContract(t *testing.T) {
	for _, usage := range []string{"REFERENCE", "DELIVERABLE"} {
		var row Declaration
		if err := json.Unmarshal([]byte(`{"id":"docs","type":"FILE","name":"文档","usage":"`+usage+`"}`), &row); err != nil {
			t.Fatal(err)
		}
		if err := ValidateDeclarations([]Declaration{row}, true); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(row)
		var persisted map[string]any
		json.Unmarshal(raw, &persisted)
		if persisted["usage"] != usage {
			t.Fatalf("usage lost: %s", raw)
		}
	}
	var row Declaration
	if err := json.Unmarshal([]byte(`{"id":"docs","type":"FILE","name":"文档","usage":"INVALID"}`), &row); err == nil && ValidateDeclarations([]Declaration{row}, true) == nil {
		t.Fatal("invalid usage accepted")
	}
}
