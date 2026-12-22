package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
)

const validManualContextEvent = `{
  "event_id": "manual-dev-001",
  "module": "context",
  "event_type": "sync_file",
  "namespace_id": "default",
  "occurred_at": "2026-08-21T10:00:00Z",
  "schema_version": 1,
  "trace_id": "manual-dev-trace-001",
  "payload": {
    "sync_mode": "OBJECT_DIRTY",
    "object_type": "task_artifact",
    "object_id": "00000000-0000-4000-8000-000000000301"
  }
}`

type recordingDirectConsumer struct {
	delivery messagequeue.Delivery
	stream   string
	outcome  string
	err      error
}

func (c *recordingDirectConsumer) ConsumeDelivery(_ context.Context, delivery messagequeue.Delivery, stream string) (string, error) {
	c.delivery = delivery
	c.stream = stream
	return c.outcome, c.err
}

func TestManualConsumerHandlerInvokesConsumerEntryDirectly(t *testing.T) {
	cfg := manualConsumeTestConfig()
	consumer := &recordingDirectConsumer{outcome: "created"}
	mux := http.NewServeMux()
	if err := registerManualConsumerHandler(mux, cfg, consumer); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, cfg.Server.ManualConsume.Path, bytes.NewBufferString(validManualContextEvent))
	request.Header.Set("Authorization", "Bearer dev-test-token")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if consumer.stream != "context-file-manual" {
		t.Fatalf("stream = %q", consumer.stream)
	}
	if consumer.delivery.Topic != cfg.Modules.Context.Consumer.FileTopic {
		t.Fatalf("source topic = %q", consumer.delivery.Topic)
	}
	if got := string(consumer.delivery.Key); got != "default:task_artifact:00000000-0000-4000-8000-000000000301" {
		t.Fatalf("key = %q", got)
	}
	if string(consumer.delivery.Value) != validManualContextEvent {
		t.Fatal("consumer delivery differs from request body")
	}
}

func TestManualConsumerHandlerPassesInvalidEventToConsumer(t *testing.T) {
	cfg := manualConsumeTestConfig()
	consumer := &recordingDirectConsumer{outcome: "dlq"}
	mux := http.NewServeMux()
	if err := registerManualConsumerHandler(mux, cfg, consumer); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, cfg.Server.ManualConsume.Path, bytes.NewBufferString(`{"event_id":"invalid"}`))
	request.Header.Set("Authorization", "Bearer dev-test-token")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if string(consumer.delivery.Value) != `{"event_id":"invalid"}` {
		t.Fatal("invalid event did not reach consumer unchanged")
	}
}

func TestManualConsumerHandlerRequiresBearerToken(t *testing.T) {
	cfg := manualConsumeTestConfig()
	mux := http.NewServeMux()
	if err := registerManualConsumerHandler(mux, cfg, &recordingDirectConsumer{}); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, cfg.Server.ManualConsume.Path, bytes.NewBufferString(validManualContextEvent))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestManualConsumerHandlerReportsConsumerFailure(t *testing.T) {
	cfg := manualConsumeTestConfig()
	mux := http.NewServeMux()
	consumer := &recordingDirectConsumer{err: errors.New("consumer unavailable")}
	if err := registerManualConsumerHandler(mux, cfg, consumer); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, cfg.Server.ManualConsume.Path, bytes.NewBufferString(validManualContextEvent))
	request.Header.Set("Authorization", "Bearer dev-test-token")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func manualConsumeTestConfig() config.Config {
	cfg := config.DefaultConfig()
	cfg.Runtime.Env = "dev"
	cfg.Server.ManualConsume.Enabled = true
	cfg.Server.ManualConsume.Token = "dev-test-token"
	cfg.Platform.Kafka.Enabled = true
	cfg.Platform.Kafka.Brokers = []string{"127.0.0.1:9092"}
	cfg.Modules.Context.Consumer.Enabled = true
	cfg.Modules.Context.Consumer.Driver = "kafka"
	cfg.Modules.Context.Consumer.FileTopic = "gateai-aicp-data-context-file"
	cfg.Modules.Context.Consumer.FileRetryTopic = "gateai-aicp-data-context-file-retry"
	cfg.Modules.Context.Consumer.DLQTopic = "gateai-aicp-data-context-dlq"
	cfg.Modules.Context.Consumer.FileGroup = "gateai-aicp-data-context-file"
	cfg.Modules.Context.Features.FileConsumer = true
	return cfg
}
