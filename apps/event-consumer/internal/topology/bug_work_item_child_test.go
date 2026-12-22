package topology

import (
	"path/filepath"
	"testing"
)

func TestBugCreateEmitsWorkItemWithoutRequestTimeWindow(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}

	created := loaded.MatchRoute("POST", "/api/bugs")
	if created == nil || created.RouteCfg.EmitProfile != "bugWorkItemCreate" {
		t.Fatalf("bug create emit profile = %#v", created)
	}
	updated := loaded.MatchRoute("PATCH", "/api/bugs/bug-1")
	if updated == nil || updated.RouteCfg.EmitProfile != "bugWorkItemChanges" {
		t.Fatalf("bug update emit profile = %#v", updated)
	}

	var createChild, updateChild *ChildConfig
	for i := range created.ResourceCfg.Children {
		child := &created.ResourceCfg.Children[i]
		if child.EntityType != "workItem" {
			continue
		}
		switch child.WhenProfile {
		case "bugWorkItemCreate":
			createChild = child
		case "bugWorkItemChanges":
			updateChild = child
		}
	}
	if createChild == nil || createChild.Event != "created" || createChild.ChangedAt != "" || createChild.EventByChange {
		t.Fatalf("unexpected create child config: %#v", createChild)
	}
	if updateChild == nil || updateChild.ChangedAt != "work_items.updated_at" || !updateChild.EventByChange {
		t.Fatalf("unexpected update child config: %#v", updateChild)
	}
}
