package workflowexecution

import (
	"encoding/json"
	"testing"
)

func TestManualFormGraph(t *testing.T) {
	raw := json.RawMessage(`{"nodes":[{"id":"b","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"}]}},{"id":"a","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"priority"}]}}],"edges":[{"source":"a","target":"b"}]}`)
	nodes, err := ParseGraph(raw)
	if err != nil || len(nodes) != 2 || nodes[0].ID != "a" {
		t.Fatalf("serial order: %v %v", nodes, err)
	}
	var graph map[string]any
	json.Unmarshal(raw, &graph)
	graph["edges"] = []any{}
	invalid, _ := json.Marshal(graph)
	if _, err = ParseGraph(invalid); err == nil {
		t.Fatal("disconnected graph accepted")
	}
	graph["edges"] = []any{map[string]any{"source": "a", "target": "b"}, map[string]any{"source": "b", "target": "a"}}
	invalid, _ = json.Marshal(graph)
	if _, err = ParseGraph(invalid); err == nil {
		t.Fatal("cycle accepted")
	}
}
func TestFormUsesCatalogNotUntrustedMapping(t *testing.T) {
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "priority"}}}
	fields, err := ResolveFields(schema)
	if err != nil || len(fields) != 2 || fields[0].UpdateKey != "title" || !fields[0].Required {
		t.Fatalf("fields: %v %v", fields, err)
	}
	if err := ValidateForm(fields, map[string]any{"title": "", "priority": "P1"}); err == nil {
		t.Fatal("missing title accepted")
	}
	if err := ValidateForm(fields, map[string]any{"title": "需求", "priority": "invalid"}); err == nil {
		t.Fatal("bad enum accepted")
	}
	if err := ValidateForm(fields, map[string]any{"title": "需求", "priority": "P1", "status": "DONE"}); err == nil {
		t.Fatal("undeclared field accepted")
	}
	if err := ValidateForm(fields, map[string]any{"title": "需求", "priority": "P1"}); err != nil {
		t.Fatal(err)
	}
	schema.Fields = append(schema.Fields, Field{Key: "status"})
	if _, err := ResolveFields(schema); err == nil {
		t.Fatal("state field accepted")
	}
}

func TestRefreshMergePreservesManualAndRejectsConcurrentChange(t *testing.T) {
	base := Values{"title": "old", "priority": "P1"}
	draft := Values{"title": "mine", "priority": "P1"}
	current := Values{"title": "old", "priority": "P2"}
	got, err := MergeForm(base, draft, current, nil)
	if err != nil || got["title"] != "mine" || got["priority"] != "P2" {
		t.Fatalf("merge %v %v", got, err)
	}
	current["title"] = "theirs"
	if _, err = MergeForm(base, draft, current, nil); err == nil {
		t.Fatal("conflict ignored")
	}
	got, err = MergeForm(base, draft, current, []Resolution{{"title", "theirs", "mine"}})
	if err != nil || got["title"] != "mine" {
		t.Fatal(got, err)
	}
	if _, err = MergeForm(base, draft, current, []Resolution{{"title", "outdated", "mine"}}); err == nil {
		t.Fatal("stale resolution accepted")
	}
}
