package logic

import (
	"encoding/json"
	"testing"
)

func TestLookupQueryViewFilterDictRule(t *testing.T) {
	rule, ok := lookupQueryViewFilterDictRule("requirement", "project")
	if !ok || rule.ResolveKind != filterDictResolveProject {
		t.Fatalf("requirement.project lookup failed: %#v ok=%v", rule, ok)
	}
	if !rule.PersistOnRead {
		t.Fatal("requirement.project should PersistOnRead")
	}
	if _, ok := lookupQueryViewFilterDictRule("requirement", "priority"); ok {
		t.Fatal("priority should not be in whitelist")
	}
}

func TestExtractFilterValueIDs(t *testing.T) {
	got := extractFilterValueIDs([]any{" a ", "b", "a", ""})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %#v", got)
	}
}

func TestCollectAndApplyFilterDictsNested(t *testing.T) {
	raw := `{
		"logic":"and",
		"children":[
			{"field":"project","operator":"in","value":["p1","p2"]},
			{"field":"lead_business","operator":"in","value":["b1"]},
			{"field":"priority","operator":"eq","value":"P0"}
		]
	}`
	var root QueryFilterNode
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		t.Fatal(err)
	}
	missing := map[filterDictResolveKind]map[string]struct{}{}
	collectMissingFilterDictIDs("requirement", &root, missing)
	if len(missing[filterDictResolveProject]) != 2 {
		t.Fatalf("project missing = %#v", missing[filterDictResolveProject])
	}
	if len(missing[filterDictResolveBusiness]) != 1 {
		t.Fatalf("business missing = %#v", missing[filterDictResolveBusiness])
	}

	resolved := map[filterDictResolveKind]map[string]string{
		filterDictResolveProject:  {"p1": "项目A", "p2": "项目B"},
		filterDictResolveBusiness: {"b1": "业务线甲"},
	}
	changed, shouldPersist := applyFilterDicts("requirement", &root, resolved)
	if !changed {
		t.Fatal("expected changed")
	}
	if !shouldPersist {
		t.Fatal("expected shouldPersist for PersistOnRead rules")
	}
	if root.Children[0].Dicts["p1"] != "项目A" || root.Children[1].Dicts["b1"] != "业务线甲" {
		t.Fatalf("dicts not applied: %#v %#v", root.Children[0].Dicts, root.Children[1].Dicts)
	}

	missing2 := map[filterDictResolveKind]map[string]struct{}{}
	collectMissingFilterDictIDs("requirement", &root, missing2)
	if len(missing2) != 0 {
		t.Fatalf("expected no missing after apply, got %#v", missing2)
	}
}

func TestApplyFilterDictsPersistOnReadFlag(t *testing.T) {
	rule := queryViewFilterDictRule{
		Entity: "requirement", Key: "project",
		ResolveKind:   filterDictResolveProject,
		PersistOnRead: false,
	}
	node := &QueryFilterNode{
		Field: "project", Operator: "in", Value: []any{"p1"},
	}
	names := map[string]string{"p1": "项目A"}
	changed, shouldPersist := applyFilterDictsWithRule(rule, node, names)
	if !changed {
		t.Fatal("expected changed")
	}
	if shouldPersist {
		t.Fatal("PersistOnRead=false must not request persist")
	}
	if node.Dicts["p1"] != "项目A" {
		t.Fatalf("dicts = %#v", node.Dicts)
	}

	rule.PersistOnRead = true
	node2 := &QueryFilterNode{
		Field: "project", Operator: "in", Value: []any{"p1"},
	}
	changed, shouldPersist = applyFilterDictsWithRule(rule, node2, names)
	if !changed || !shouldPersist {
		t.Fatalf("PersistOnRead=true: changed=%v shouldPersist=%v", changed, shouldPersist)
	}
}
