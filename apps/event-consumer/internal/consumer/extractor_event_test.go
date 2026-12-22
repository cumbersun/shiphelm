package consumer

import (
	"testing"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
)

func TestExtractResourceIDFromRequestEvent(t *testing.T) {
	event := model.RequestEvent{RequestID: "change-1", TraceID: "trace-1"}
	resource := &topology.ResourceConfig{Extractor: &topology.ExtractorConfig{
		Rules:  []topology.ExtractorRule{{From: "event", Param: "requestId"}},
		Target: "aggregateId",
	}}
	got, err := ExtractResourceID(event, &topology.RouteConfig{}, resource)
	if err != nil {
		t.Fatalf("ExtractResourceID() error = %v", err)
	}
	if got != "change-1" {
		t.Fatalf("resource id = %q, want change-1", got)
	}
}

func TestExtractResourceIDFallsBackToSyntheticResponse(t *testing.T) {
	event := model.RequestEvent{ResponseBody: `{"id":"reconcile-batch-1"}`}
	resource := &topology.ResourceConfig{Extractor: &topology.ExtractorConfig{
		Rules: []topology.ExtractorRule{
			{From: "event", Param: "requestId"},
			{From: "response", Path: "$.id"},
		},
		Target: "aggregateId",
	}}
	got, err := ExtractResourceID(event, &topology.RouteConfig{}, resource)
	if err != nil {
		t.Fatalf("ExtractResourceID() error = %v", err)
	}
	if got != "reconcile-batch-1" {
		t.Fatalf("resource id = %q, want reconcile-batch-1", got)
	}
}
