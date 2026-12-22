package topology

import (
	"path/filepath"
	"testing"
)

func TestTaskCompletionDoesNotEmitArtifacts(t *testing.T) {
	t.Parallel()
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	match := loaded.MatchRoute("POST", "/internal/v1/tasks/task-1/result")
	if match == nil || match.RouteCfg == nil {
		t.Fatal("task completion route is not configured")
	}
	if match.Resource != "task" || match.RouteCfg.Event != "completed" {
		t.Fatalf("task completion match = resource %q event %q", match.Resource, match.RouteCfg.Event)
	}
	if match.RouteCfg.EmitProfile != "" {
		t.Fatalf("emitProfile = %q, want empty", match.RouteCfg.EmitProfile)
	}
	if len(match.RouteCfg.EmitChildren) != 0 {
		t.Fatalf("emitChildren = %#v, want empty", match.RouteCfg.EmitChildren)
	}

	for _, child := range match.ResourceCfg.Children {
		if child.EntityType == "artifact" {
			t.Fatalf("task completion must not configure an artifact child: %#v", child)
		}
	}
}
