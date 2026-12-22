package consumer

import (
	"path/filepath"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/topology"
)

func TestPersonnelMutationRoutesReachParentOutbox(t *testing.T) {
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatal(err)
	}
	routes := []struct{ method, path, event string }{
		{"POST", "/api/requirements/req-1/members", "requirement.updated"},
		{"PATCH", "/api/requirements/req-1/members", "requirement.updated"},
		{"DELETE", "/api/requirements/req-1/members/user-1", "requirement.updated"},
		{"PUT", "/api/requirements/req-1/tags", "requirement.updated"},
		{"POST", "/api/projects/project-1/members", "project.members_changed"},
		{"PATCH", "/api/projects/project-1/members", "project.members_changed"},
		{"DELETE", "/api/projects/project-1/members/user-1", "project.members_changed"},
	}
	for _, route := range routes {
		t.Run(route.method+route.path, func(t *testing.T) {
			match := loaded.MatchRoute(route.method, route.path)
			if match == nil {
				t.Fatalf("route missing from the Event Consumer")
			}
			if got := DetermineEventType(route.method, match.RouteCfg, match.ResourceCfg); got != route.event {
				t.Fatalf("event = %s, want %s", got, route.event)
			}
		})
	}
}

func TestAggregateVersionUsesObjectUpdatedAt(t *testing.T) {
	completedAt := time.Date(2026, 8, 17, 6, 8, 6, 702_000_000, time.UTC)
	payload := map[string]any{"updatedAt": int64(1_786_946_884)}

	got := aggregateVersion(payload, completedAt)
	want := int64(1_786_946_884) * int64(time.Second)
	if got != want {
		t.Fatalf("aggregateVersion() = %d, want business updatedAt %d", got, want)
	}
	if got >= completedAt.UnixNano() {
		t.Fatalf("aggregateVersion() = %d, must not use later request completion %d", got, completedAt.UnixNano())
	}
}

func TestAggregateVersionAcceptsTimestampRepresentations(t *testing.T) {
	want := time.Date(2026, 8, 17, 6, 8, 4, 0, time.UTC).UnixNano()
	tests := []struct {
		name  string
		value any
	}{
		{name: "unix seconds", value: int64(1_786_946_884)},
		{name: "unix milliseconds", value: int64(1_786_946_884_000)},
		{name: "unix nanoseconds", value: want},
		{name: "rfc3339", value: "2026-08-17T06:08:04Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := aggregateVersion(map[string]any{"updatedAt": tt.value}, time.Time{})
			if got != want {
				t.Fatalf("aggregateVersion() = %d, want %d", got, want)
			}
		})
	}
}

func TestAggregateVersionFallsBackToRequestCompletion(t *testing.T) {
	completedAt := time.Date(2026, 8, 17, 6, 8, 6, 702_000_000, time.UTC)
	if got := aggregateVersion(map[string]any{}, completedAt); got != completedAt.UnixNano() {
		t.Fatalf("aggregateVersion() = %d, want fallback %d", got, completedAt.UnixNano())
	}
}

func TestAggregateVersionForRouteUsesOccurrenceForRelationshipMutation(t *testing.T) {
	completedAt := time.Date(2026, 8, 20, 8, 41, 55, 356_231_000, time.UTC)
	payload := map[string]any{"updatedAt": int64(1_786_944_531)}
	route := &topology.RouteConfig{VersionSource: "occurredAt"}

	if got := aggregateVersionForRoute(payload, completedAt, route); got != completedAt.UnixNano() {
		t.Fatalf("aggregateVersionForRoute() = %d, want request completion %d", got, completedAt.UnixNano())
	}
}
