package topology

import (
	"path/filepath"
	"testing"
)

func TestWorkbenchTransitionProducesWorkItemStatusChanged(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	match := loaded.MatchRouteForResource(
		"workItem",
		"POST",
		"/api/workbench/work-items/work-item-1/transition",
	)
	if match == nil {
		t.Fatal("workbench work-item transition route is missing")
	}
	if match.RouteCfg.Event != "statusChanged" {
		t.Fatalf("event = %q, want statusChanged", match.RouteCfg.Event)
	}
	if match.RouteCfg.EmitProfile != "workbenchStatusChanged" {
		t.Fatalf("emitProfile = %q, want workbenchStatusChanged", match.RouteCfg.EmitProfile)
	}
	if got := match.ResourceCfg.Events[match.RouteCfg.Event]; got != "work_item.status_changed" {
		t.Fatalf("resolved event = %q, want work_item.status_changed", got)
	}

	wantChildren := map[string]bool{"requirementNode": true, "requirement": true}
	for _, child := range match.RouteCfg.EmitChildren {
		delete(wantChildren, child)
	}
	if len(wantChildren) != 0 {
		t.Fatalf("workbench transition missing emitted children: %v", wantChildren)
	}
}

func TestWorkbenchTransitionChildrenUseRouteProfile(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	workItem := loaded.Resources["workItem"]
	if workItem == nil {
		t.Fatal("workItem resource is missing")
	}
	want := map[string]bool{"requirementNode": false, "requirement": false}
	for _, child := range workItem.Children {
		if _, ok := want[child.EntityType]; ok && child.WhenProfile == "workbenchStatusChanged" {
			want[child.EntityType] = true
		}
	}
	for entityType, found := range want {
		if !found {
			t.Fatalf("%s child is missing workbenchStatusChanged profile", entityType)
		}
	}
}
