package contextservice_test

import (
	"context"
	"errors"
	"testing"

	contextservice "gateai_aicp/apps/data-platform/internal/service/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type recordingPipeline struct {
	calls int
	req   domain.ProcessRequest
}

func (p *recordingPipeline) Process(_ context.Context, req domain.ProcessRequest) (domain.ProcessResult, error) {
	p.calls++
	p.req = req
	return domain.ProcessResult{Ref: req.Ref}, nil
}

func TestScaffoldServiceHasExplicitUnimplementedResult(t *testing.T) {
	service, err := contextservice.New("default", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Process(context.Background(), domain.ProcessRequest{
		Ref: domain.ObjectRef{
			SyncMode:   contextv1.SyncModeObjectDirty,
			ObjectType: contextv1.ObjectTaskArtifact,
			ObjectID:   "artifact-1",
		},
		Trigger: domain.TriggerRealtime,
		EventID: "event-1",
	})
	var processingErr *domain.ProcessingError
	if !errors.As(err, &processingErr) || processingErr.Code != "CONTEXT_PIPELINE_NOT_IMPLEMENTED" {
		t.Fatalf("Process() error = %v", err)
	}
}

func TestServiceAppliesConfiguredNamespaceWhenRequestOmitsIt(t *testing.T) {
	pipeline := &recordingPipeline{}
	service, err := contextservice.New(" default ", nil, pipeline)
	if err != nil {
		t.Fatal(err)
	}
	request := validServiceRequest()
	request.Ref.NamespaceID = ""
	if _, err := service.Process(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if pipeline.calls != 1 || pipeline.req.Ref.NamespaceID != "default" {
		t.Fatalf("pipeline calls = %d, namespace = %q", pipeline.calls, pipeline.req.Ref.NamespaceID)
	}
}

func TestServiceRejectsCrossNamespaceRequestBeforePipeline(t *testing.T) {
	pipeline := &recordingPipeline{}
	service, err := contextservice.New("default", nil, pipeline)
	if err != nil {
		t.Fatal(err)
	}
	request := validServiceRequest()
	request.Ref.NamespaceID = "another-namespace"
	_, err = service.Process(context.Background(), request)
	var processingErr *domain.ProcessingError
	if !errors.As(err, &processingErr) || processingErr.Code != "CONTEXT_NAMESPACE_MISMATCH" || processingErr.Retryable {
		t.Fatalf("Process() error = %#v", err)
	}
	if pipeline.calls != 0 {
		t.Fatalf("pipeline calls = %d, want 0", pipeline.calls)
	}
}

func validServiceRequest() domain.ProcessRequest {
	return domain.ProcessRequest{
		Ref: domain.ObjectRef{
			NamespaceID: "default", SyncMode: contextv1.SyncModeObjectDirty,
			ObjectType: contextv1.ObjectTaskArtifact, ObjectID: "artifact-1",
		},
		Trigger: domain.TriggerRealtime,
		EventID: "event-1",
	}
}
