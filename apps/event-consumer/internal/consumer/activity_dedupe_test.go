package consumer

import (
	"context"
	"testing"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
)

func TestActivityDedupeKeyUsesOperationID(t *testing.T) {
	got := activityDedupeKey(model.RequestEvent{OperationID: "op-1", RequestID: "request-1"}, "activity.comment.created", "comment-1")
	want := "op-1:activity:comment-1:activity.comment.created"
	if got != want {
		t.Fatalf("dedupe key = %q, want %q", got, want)
	}
}

func TestActivityDedupeKeyFallsBackToRequestID(t *testing.T) {
	got := activityDedupeKey(model.RequestEvent{RequestID: "request-1"}, "activity.comment.deleted", "comment-1")
	want := "request-1:activity:comment-1:activity.comment.deleted"
	if got != want {
		t.Fatalf("dedupe key = %q, want %q", got, want)
	}
}

func TestActivityDedupeKeyRequiresIdentity(t *testing.T) {
	if got := activityDedupeKey(model.RequestEvent{}, "activity.comment.created", "comment-1"); got != "" {
		t.Fatalf("missing operation identity produced %q", got)
	}
}

func TestProcessMatchedEventSkipsFailedHTTPResponse(t *testing.T) {
	c := &Consumer{}
	err := c.processMatchedEventInLane(context.Background(), model.RequestEvent{StatusCode: 422}, &topology.RouteMatch{}, "default", false)
	if err != nil {
		t.Fatalf("failed request should be skipped, got %v", err)
	}
}
