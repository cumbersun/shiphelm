package agentmcp

import "testing"

func TestAcceptanceMissionReadMapping(t *testing.T) {
	method, path, ok := EquivalentPlatformRoute("GET", "/api/agent/missions/11111111-1111-4111-8111-111111111111")
	if !ok || method != "GET" || path != "/api/missions/:id" {
		t.Fatalf("missing Mission read boundary: %s %s %v", method, path, ok)
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if _, _, ok := EquivalentPlatformRoute(method, "/api/agent/missions/id"); ok {
			t.Fatal("unexpected write mapping")
		}
	}
}

func TestAcceptanceMissionWritesHaveSeparateWebBoundaries(t *testing.T) {
	for _, tt := range []struct{ path, method, web string }{
		{"/api/agent/missions/id/acceptance/result", "PUT", "/api/missions/:id/acceptance/result"},
		{"/api/agent/missions/id/acceptance/actions", "PATCH", "/api/missions/:id"},
	} {
		method, web, ok := EquivalentPlatformRoute("POST", tt.path)
		if !ok || method != tt.method || web != tt.web {
			t.Fatalf("incorrect write boundary: %s %s", method, web)
		}
	}
}
