package contextconsumer_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	contextconsumer "gateai_aicp/apps/data-platform/internal/consumer/context"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
)

type mockProcessor struct {
	processed atomic.Int64
	requests  chan domain.ProcessRequest
}

func (*mockProcessor) Ready(context.Context) error { return nil }
func (p *mockProcessor) Process(_ context.Context, request domain.ProcessRequest) (domain.ProcessResult, error) {
	p.processed.Add(1)
	if p.requests != nil {
		p.requests <- request
	}
	return domain.ProcessResult{Outcome: domain.OutcomeCreated}, nil
}

func TestMockKafkaConsumerProcessesAndAcknowledgesFileEvent(t *testing.T) {
	stream, err := messagequeue.NewMockKafka(4)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig().Modules.Context
	cfg.Consumer.Enabled = true
	cfg.Workers.FileConcurrency = 1
	processor := &mockProcessor{}
	consumer, err := contextconsumer.New(cfg, processor, stream)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := consumer.Start(ctx); err != nil {
		t.Fatal(err)
	}
	eventPath := filepath.Join("..", "..", "..", "..", "..", "packages", "data-platform-contract", "testdata", "context", "file_dirty_v1.json")
	event, err := os.ReadFile(eventPath)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := stream.Publish(ctx, event)
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 3*time.Second)
	defer waitCancel()
	result, err := receipt.Wait(waitCtx)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Acked || result.Error != nil || processor.processed.Load() != 1 {
		t.Fatalf("result = %#v, processed = %d", result, processor.processed.Load())
	}
	if err := consumer.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestMockKafkaConsumerNormalizesLegacyActivityAttachmentAlias(t *testing.T) {
	stream, err := messagequeue.NewMockKafka(2)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig().Modules.Context
	cfg.Consumer.Enabled = true
	cfg.Workers.FileConcurrency = 1
	processor := &mockProcessor{requests: make(chan domain.ProcessRequest, 1)}
	consumer, err := contextconsumer.New(cfg, processor, stream)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := consumer.Start(ctx); err != nil {
		t.Fatal(err)
	}
	event := []byte(`{
		"event_id":"10000000-0000-4000-8000-000000000009",
		"module":"context",
		"event_type":"sync_file",
		"namespace_id":"default",
		"occurred_at":"2026-09-01T08:00:00Z",
		"schema_version":1,
		"payload":{"sync_mode":"OBJECT_DIRTY","object_type":"task_artifact","object_id":"activity_attachment:attachment-1"}
	}`)
	receipt, err := stream.Publish(ctx, event)
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 3*time.Second)
	defer waitCancel()
	result, err := receipt.Wait(waitCtx)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Acked || result.Error != nil {
		t.Fatalf("result=%#v", result)
	}
	select {
	case request := <-processor.requests:
		if request.Ref.ObjectType != "activity_attachment" || request.Ref.ObjectID != "attachment-1" {
			t.Fatalf("unexpected normalized request: %+v", request)
		}
	case <-waitCtx.Done():
		t.Fatal("normalized request was not processed")
	}
	if err := consumer.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestMockKafkaConsumerRejectsInvalidEnvelopeWithoutStopping(t *testing.T) {
	stream, err := messagequeue.NewMockKafka(4)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig().Modules.Context
	cfg.Consumer.Enabled = true
	cfg.Workers.FileConcurrency = 1
	consumer, err := contextconsumer.New(cfg, &mockProcessor{}, stream)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := consumer.Start(ctx); err != nil {
		t.Fatal(err)
	}
	receipt, err := stream.Publish(ctx, []byte("not-json"))
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 3*time.Second)
	defer waitCancel()
	result, err := receipt.Wait(waitCtx)
	if err != nil {
		t.Fatal(err)
	}
	if result.Acked || result.Error == nil || errors.Is(result.Error, context.Canceled) {
		t.Fatalf("result = %#v", result)
	}
	if err := consumer.Ready(context.Background()); err != nil {
		t.Fatalf("consumer stopped after rejected delivery: %v", err)
	}
	if err := consumer.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestConsumeDeliveryUsesSameConsumerProcessingEntry(t *testing.T) {
	stream, err := messagequeue.NewMockKafka(1)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig().Modules.Context
	cfg.Consumer.Enabled = true
	cfg.Workers.FileConcurrency = 1
	processor := &mockProcessor{}
	consumer, err := contextconsumer.New(cfg, processor, stream)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := consumer.Start(ctx); err != nil {
		t.Fatal(err)
	}
	eventPath := filepath.Join("..", "..", "..", "..", "..", "packages", "data-platform-contract", "testdata", "context", "file_dirty_v1.json")
	event, err := os.ReadFile(eventPath)
	if err != nil {
		t.Fatal(err)
	}
	var acknowledged atomic.Bool
	delivery := messagequeue.NewDeliveryWithMetadata(
		"gateai-aicp-data-context-file",
		[]byte("default:task_artifact:artifact-1"),
		event,
		nil,
		func() error { acknowledged.Store(true); return nil },
		func(cause error) error { return cause },
	)
	outcome, err := consumer.ConsumeDelivery(ctx, delivery, contextconsumer.ManualStreamName)
	if err != nil {
		t.Fatal(err)
	}
	if outcome != "created" || !acknowledged.Load() || processor.processed.Load() != 1 {
		t.Fatalf("outcome = %q, acknowledged = %t, processed = %d", outcome, acknowledged.Load(), processor.processed.Load())
	}
	if err := consumer.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
