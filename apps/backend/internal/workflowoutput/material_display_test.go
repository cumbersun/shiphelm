package workflowoutput

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestFileLinkResultMaterialDetails(t *testing.T) {
	for _, kind := range []string{"FILE", "LINK"} {
		payload := `"url":"https://example.com/doc"`
		if kind == "FILE" {
			payload = `"file":{"fileId":"f","name":"a.md"}`
		}
		raw := `{"outputId":"doc","type":"` + kind + `",` + payload + `,"metadata":{"custom":"evidence"},"display":{"detailFields":[{"field":"custom","label":"说明"}]}}`
		var result Result
		if err := json.Unmarshal([]byte(raw), &result); err != nil {
			t.Fatal(err)
		}
		if _, err := ValidateResults([]Declaration{{ID: "doc", Type: kind, Name: "材料"}}, []Result{result}, nil); err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(result)
		if !strings.Contains(string(encoded), `"custom":"evidence"`) {
			t.Fatal(string(encoded))
		}
		result.Metadata["custom"] = []any{"not scalar"}
		if _, err := ValidateResults([]Declaration{{ID: "doc", Type: kind, Name: "材料"}}, []Result{result}, nil); err == nil {
			t.Fatal("invalid details accepted")
		}
	}
}
func TestMaterialDisplayBoundsAndUnknownFields(t *testing.T) {
	for _, raw := range []string{
		`{"metadata":{"x":{}},"display":{"detailFields":[]}}`,
		`{"display":{"detailFields":[{"field":"x","label":"x"},{"field":"x","label":"y"}]}}`,
		`{"display":{}}`,
		`{"metadata":{"x":"` + strings.Repeat("x", 4001) + `"}}`,
	} {
		var d MaterialDetails
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		if ValidateMaterialDetails(d) == nil {
			t.Fatal("accepted", raw)
		}
	}
	for _, raw := range []string{`{"display":{"script":"alert(1)","detailFields":[]}}`, `{"display":{"detailFields":[{"field":"x","label":"x","html":true}]}}`} {
		var r Result
		if err := json.Unmarshal([]byte(raw), &r); err == nil {
			t.Fatal("unknown display property accepted")
		}
	}
	if ValidateMaterialDetails(MaterialDetails{}) != nil {
		t.Fatal("legacy result rejected")
	}
}

func TestHistoryRequirementsExampleSchemaAndData(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/api/examples/workflow-history-requirements.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := ParseSchema(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("../../../../docs/api/examples/workflow-history-requirements.result.json")
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err = json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if err = ValidateValue(schema, value, "data"); err != nil {
		t.Fatal(err)
	}
	value["requirements"] = []any{map[string]any{"title": "需求", "requirementId": "358e9d98-d4e1-4d2e-a179-aa2989668fc9", "url": "https://example.com/requirement", "contextNote": "关联说明", "reference": "参考"}}
	if err = ValidateValue(schema, value, "data"); err != nil {
		t.Fatal(err)
	}
}
