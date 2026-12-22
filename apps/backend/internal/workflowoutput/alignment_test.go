package workflowoutput

import (
	"encoding/json"
	"testing"
)

func TestMaterialVersionsAreIndependentOfDeclaration(t *testing.T) {
	declaration := Declaration{ID: "prototype", Type: "HTML", Name: "交互原型", Required: true, Delivery: "MATERIALS", Presentation: "DOCUMENT"}
	materials := []Material{{ArtifactID: "index", Version: 1, Name: "index.html", Type: "HTML", Source: "GENERATED", Content: stringPointer("<h1>v1</h1>")}, {ArtifactID: "index", Version: 2, Name: "index.html", Type: "HTML", Source: "GENERATED", FileID: "file-v2"}, {ArtifactID: "scene", Version: 1, Name: "scene.html", Type: "HTML", Source: "GENERATED", Content: stringPointer("<p>scene</p>")}}
	rows, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "prototype", Type: "HTML", Materials: materials}}, nil)
	if err != nil || len(rows[0].Materials) != 3 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	for _, mutate := range []func([]Material) []Material{
		func(m []Material) []Material { return append(m, m[0]) },
		func(m []Material) []Material { m[0].Version = 0; return m },
		func(m []Material) []Material { m[0].Type = "MARKDOWN"; return m },
		func(m []Material) []Material { m[0].FileID = "mixed"; return m },
	} {
		bad := mutate(append([]Material(nil), materials...))
		if _, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "prototype", Type: "HTML", Materials: bad}}, nil); err == nil {
			t.Fatal("invalid materials accepted")
		}
	}
	if _, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "prototype", Type: "HTML", Materials: materials, Content: stringPointer("mixed")}}, nil); err == nil {
		t.Fatal("mixed inline and materials accepted")
	}
}
func TestBusinessViewsAndFormatsAreValidatedSeparately(t *testing.T) {
	declaration := Declaration{ID: "review", Type: "JSON", Name: "评审材料", Required: true, Delivery: "MATERIALS", Presentation: "REVIEW_MATERIALS"}
	results := []Result{{OutputID: "review", Type: "JSON", Materials: []Material{{ArtifactID: "prd", Version: 2, Name: "PRD.md", Type: "MARKDOWN", Source: "GENERATED", FileID: "prd-file"}, {ArtifactID: "context", Version: 1, Name: "业务规则", Type: "TEXT", Source: "CONTEXT", FileID: "context-file"}}}}
	if _, err := ValidateResults([]Declaration{declaration}, results, nil); err != nil {
		t.Fatal(err)
	}
	for _, row := range []Declaration{
		{ID: "bad", Type: "HTML", Name: "x", Presentation: "FORM"},
		{ID: "bad", Type: "FORM", Name: "x", Delivery: "MATERIALS"},
		{ID: "bad", Type: "JSON", Name: "x", Delivery: "INLINE", Presentation: "CONTEXT_LIST", JSONSchema: json.RawMessage(`{"type":"object"}`)},
		{ID: "bad", Type: "JSON", Name: "x", Delivery: "MATERIALS", Presentation: "STRUCTURED"},
	} {
		if err := ValidateDeclarations([]Declaration{row}, true); err == nil {
			t.Fatalf("accepted %+v", row)
		}
	}
}
func TestStepGateRequiresExplicitHumanConfirmation(t *testing.T) {
	if err := ValidateStepGate(&StepGate{Mode: "USER_CONFIRM", ActionLabel: "确认材料并完成"}, true); err != nil {
		t.Fatal(err)
	}
	for _, gate := range []*StepGate{{Mode: "AUTO", ActionLabel: "继续"}, {Mode: "USER_CONFIRM", ActionLabel: ""}} {
		if err := ValidateStepGate(gate, true); err == nil {
			t.Fatal("invalid gate accepted")
		}
	}
	if err := ValidateStepGate(nil, true); err != nil {
		t.Fatal("legacy gate absence rejected")
	}
}

func TestOptionalEmptyMaterialsSurviveResultRoundTrip(t *testing.T) {
	declaration := Declaration{ID: "notes", Type: "TEXT", Name: "补充", Delivery: "MATERIALS", Presentation: "DOCUMENT"}
	result := Result{OutputID: "notes", Type: "TEXT", Materials: []Material{}}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var restored Result
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateResults([]Declaration{declaration}, []Result{restored}, nil); err != nil {
		t.Fatalf("lost empty collection: %s, %v", raw, err)
	}
}

func TestContextMaterialsMustBeReferencesAndRemainStructural(t *testing.T) {
	declaration := Declaration{ID: "context", Type: "JSON", Name: "上下文", Required: true, Delivery: "MATERIALS", Presentation: "CONTEXT_LIST"}
	material := Material{ArtifactID: "business-rule", Version: 1, Name: "业务规则", Type: "MARKDOWN", Source: "CONTEXT", FileID: "not-loaded-by-validator"}
	if _, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "context", Type: "JSON", Materials: []Material{material}}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Material{
		{ArtifactID: "x", Version: 1, Name: "规则", Type: "TEXT", Source: "GENERATED", Content: stringPointer("x")},
		{ArtifactID: "x", Version: 1, Name: "规则", Type: "TEXT", Source: "INVALID", Content: stringPointer("x")},
		{ArtifactID: "x", Version: 1, Name: "规则", Type: "TEXT", Source: "CONTEXT"},
		{ArtifactID: "x", Version: 1, Name: "规则", Type: "JSON", Source: "CONTEXT", FileID: "file"},
	} {
		if _, err := ValidateResults([]Declaration{declaration}, []Result{{OutputID: "context", Type: "JSON", Materials: []Material{bad}}}, nil); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
