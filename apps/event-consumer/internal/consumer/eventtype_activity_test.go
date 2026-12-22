package consumer

import (
	"testing"

	"gateai_aicp/apps/event-consumer/internal/topology"
)

func TestDetermineActivityTopicResolvedEvent(t *testing.T) {
	resource := &topology.ResourceConfig{
		EntityType: "activity_topic",
		Events: map[string]string{
			"updated":  "activity.topic.updated",
			"resolved": "activity.topic.resolved",
		},
	}
	route := &topology.RouteConfig{EventSelector: &topology.EventSelectorConfig{
		Field: "status", Source: "request", Values: map[string]string{"resolved": "resolved"}, Default: "updated",
	}}
	if got := DetermineEventTypeFromPayload("PATCH", route, resource, map[string]any{"status": "resolved"}); got != "activity.topic.resolved" {
		t.Fatalf("resolved event = %q", got)
	}
	if got := DetermineEventTypeFromPayload("PATCH", route, resource, map[string]any{"status": "open"}); got != "activity.topic.updated" {
		t.Fatalf("updated event = %q", got)
	}
}
