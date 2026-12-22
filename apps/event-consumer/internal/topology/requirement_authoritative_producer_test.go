package topology

import (
	"path/filepath"
	"testing"
)

func TestRequirementRealtimeRoutesAreConsumed(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	for _, request := range []struct {
		method string
		path   string
	}{
		{method: "POST", path: "/api/requirements"},
		{method: "PATCH", path: "/api/requirements/req-1"},
		{method: "DELETE", path: "/api/requirements/req-1"},
		{method: "PUT", path: "/api/requirements/req-1/start"},
		{method: "PUT", path: "/api/requirements/req-1/terminate"},
		{method: "POST", path: "/api/requirements/req-1/cards/card-1/rollback"},
	} {
		if match := loaded.MatchRouteForResource("requirement", request.method, request.path); match == nil {
			t.Fatalf("event-consumer does not own requirement route %s %s", request.method, request.path)
		}
	}
}

func TestRequirementCreateEmitsCommittedChildren(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	match := loaded.MatchRouteForResource("requirement", "POST", "/api/requirements")
	if match == nil {
		t.Fatal("POST /api/requirements route is missing")
	}
	if match.RouteCfg.EmitProfile != "created" {
		t.Fatalf("emitProfile = %q, want created", match.RouteCfg.EmitProfile)
	}
	wantChildren := map[string]bool{"requirementNode": true, "workItem": true}
	for _, child := range match.RouteCfg.EmitChildren {
		delete(wantChildren, child)
	}
	if len(wantChildren) != 0 {
		t.Fatalf("POST /api/requirements missing emitted children: %v", wantChildren)
	}
}

func TestRequirementPayloadIncludesLeadBusinessID(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}
	requirement := loaded.Resources["requirement"]
	if requirement == nil {
		t.Fatal("requirement resource is missing")
	}
	for _, column := range requirement.Payload.Columns {
		if column.Name == "leadBusinessId" && column.From == "lead_business_id" {
			return
		}
	}
	t.Fatal("requirement payload must map lead_business_id to leadBusinessId")
}
