package topology

import (
	"path/filepath"
	"testing"
)

func TestREQ6943RoutesUseCanonicalResources(t *testing.T) {
	loaded, e := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ method, path, resource string }{
		{"POST", "/api/agent/missions", "mission"}, {"PATCH", "/api/agent/missions/MIS-12", "mission"}, {"DELETE", "/api/agent/missions/MIS-12", "mission"},
		{"POST", "/api/agent/missions/mis/acceptance/actions", "mission"}, {"POST", "/api/agent/missions/mis/acceptance/result", "mission"}, {"PUT", "/api/missions/mis/acceptance/result", "mission"},
		{"POST", "/api/agent/work-items/wi/artifacts", "artifact"}, {"PATCH", "/api/agent/work-items/wi/artifacts/art", "artifact"}, {"POST", "/api/agent/work-items/wi/artifacts/art/finalization", "artifact"},
		{"POST", "/api/agent/missions/mis/artifacts/links", "artifact"}, {"POST", "/api/agent/missions/mis/artifact-uploads/upload:complete", "artifact"},
		{"POST", "/api/agent/projects/prj/artifact-uploads/upload:complete", "projectMaterialArtifact"},
		{"POST", "/api/agent/requirements/REQ-12/nodes/node/rollback", "requirement"}, {"POST", "/api/agent/requirements/REQ-12/nodes/node/own-part", "requirementNode"},
		{"POST", "/api/agent/feedbacks/fb/bugs", "bug"}, {"POST", "/api/agent/feedbacks/fb/requirements", "requirement"},
	} {
		match := loaded.MatchRouteForResource(tc.resource, tc.method, tc.path)
		if match == nil {
			t.Errorf("missing %s %s -> %s", tc.method, tc.path, tc.resource)
		}
		if match != nil && (tc.path == "/api/agent/missions/mis/acceptance/actions" || tc.path == "/api/agent/missions/mis/acceptance/result" || tc.path == "/api/missions/mis/acceptance/result") && match.RouteCfg.Event != "updated" {
			t.Errorf("acceptance mutation must update existing mission: %s %s", tc.method, tc.path)
		}
	}
}
