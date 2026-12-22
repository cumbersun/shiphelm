package workflowoutput

import (
	"encoding/json"
	"testing"
)

func TestValidateResultsMatchesByIDAndChecksSchema(t *testing.T) {
	declarations := []Declaration{{ID: "report", Type: "MARKDOWN", Name: "分析", Required: true}, {ID: "structured", Type: "JSON", Name: "结论", Required: true, JSONSchema: json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"},"risks":{"type":"array","items":{"type":"string"}}},"required":["summary"],"additionalProperties":false}`)}}
	results := []Result{{OutputID: "structured", Type: "JSON", Data: json.RawMessage(`{"summary":"通过","risks":["依赖"]}`)}, {OutputID: "report", Type: "MARKDOWN", Content: stringPointer("# 分析")}}
	matched, err := ValidateResults(declarations, results, nil)
	if err != nil || len(matched) != 2 || matched[0].OutputID != "report" {
		t.Fatalf("matched=%+v err=%v", matched, err)
	}
	for name, rows := range map[string][]Result{
		"missing":    results[:1],
		"unknown":    {{OutputID: "unknown", Type: "TEXT", Content: stringPointer("x")}},
		"duplicate":  {results[0], results[0], results[1]},
		"wrong-type": {{OutputID: "report", Type: "HTML", Content: stringPointer("x")}, results[0]},
		"wrong-data": {results[1], {OutputID: "structured", Type: "JSON", Data: json.RawMessage(`{"summary":3}`)}},
		"extra-key":  {results[1], {OutputID: "structured", Type: "JSON", Data: json.RawMessage(`{"summary":"x","unknown":true}`)}},
		"mixed":      {results[1], {OutputID: "structured", Type: "JSON", Content: stringPointer("x"), Data: json.RawMessage(`{"summary":"x"}`)}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateResults(declarations, rows, nil); err == nil {
				t.Fatal("invalid result accepted")
			}
		})
	}
}
func TestDeclarationSchemaRejectsUnsupportedOrMalformedRules(t *testing.T) {
	for _, schema := range []string{`{"type":"object","$ref":"https://external"}`, `{"type":"object","required":["missing"]}`, `{"type":"array"}`, `{"type":"object","properties":{"n":{"type":"integer","enum":["x"]}}}`} {
		if err := ValidateDeclarations([]Declaration{{ID: "json", Type: "JSON", Name: "结果", JSONSchema: json.RawMessage(schema)}}, true); err == nil {
			t.Fatalf("accepted %s", schema)
		}
	}
}
func TestOptionalAndFormOutputs(t *testing.T) {
	declarations := []Declaration{{ID: "form", Type: "FORM", Name: "表单", Required: true}, {ID: "note", Type: "TEXT", Name: "补充", Required: false}}
	calls := 0
	rows, err := ValidateResults(declarations, []Result{{OutputID: "form", Type: "FORM", Data: json.RawMessage(`{"priority":"P1"}`)}}, func(data map[string]any) error { calls++; return nil })
	if err != nil || len(rows) != 1 || calls != 1 {
		t.Fatalf("rows=%v calls=%d err=%v", rows, calls, err)
	}
	if _, err := ValidateResults(declarations, []Result{{OutputID: "form", Type: "FORM", Data: json.RawMessage(`{"priority":"P1"}`)}}, nil); err == nil {
		t.Fatal("form must have validator")
	}
}
func stringPointer(value string) *string { return &value }

func TestSchemaRejectsNullKeywordsAndEmptyEnums(t *testing.T) {
	for _, raw := range []string{
		`{"type":"object","properties":null}`,
		`{"type":"object","required":null}`,
		`{"type":"object","additionalProperties":null}`,
		`{"type":"object","enum":[]}`,
		`{"type":"object","properties":{"x":{"type":"string","items":null}}}`,
	} {
		if _, err := ParseSchema(json.RawMessage(raw)); err == nil {
			t.Errorf("accepted invalid schema %s", raw)
		}
	}
}
