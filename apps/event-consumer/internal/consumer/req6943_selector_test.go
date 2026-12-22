package consumer

import (
	"gateai_aicp/apps/event-consumer/internal/topology"
	"testing"
)

func TestREQ6943MissionPatchStatusUsesNestedPatch(t *testing.T) {
	route := &topology.RouteConfig{EventSelector: &topology.EventSelectorConfig{Field: "patch.status", Source: "request", WhenPresent: "statusChanged", Default: "updated"}}
	res := &topology.ResourceConfig{Events: map[string]string{"statusChanged": "mission.status_changed", "updated": "mission.updated"}}
	for _, tc := range []struct{ body, want string }{{`{"arguments":{"patch":{"status":"done"}},"mcp_context":{}}`, "mission.status_changed"}, {`{"arguments":{"patch":{"title":"new"}},"mcp_context":{}}`, "mission.updated"}} {
		p := EventSelectorPayload(route, tc.body, "", nil)
		if got := DetermineEventTypeFromPayload("PATCH", route, res, p); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}
