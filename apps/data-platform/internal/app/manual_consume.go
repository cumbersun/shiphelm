package app

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	contextconsumer "gateai_aicp/apps/data-platform/internal/consumer/context"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
)

type directContextConsumer interface {
	ConsumeDelivery(ctx context.Context, delivery messagequeue.Delivery, streamName string) (string, error)
}

type manualConsumerHandler struct {
	config   config.ManualConsumeConfig
	topic    string
	timeout  time.Duration
	consumer directContextConsumer
}

type manualConsumeResponse struct {
	Handled     bool   `json:"handled"`
	Outcome     string `json:"outcome"`
	Stream      string `json:"stream"`
	SourceTopic string `json:"source_topic"`
	Key         string `json:"key,omitempty"`
	EventID     string `json:"event_id,omitempty"`
	TraceID     string `json:"trace_id,omitempty"`
	ObjectType  string `json:"object_type,omitempty"`
	ObjectID    string `json:"object_id,omitempty"`
}

func registerManualConsumerHandler(mux *http.ServeMux, cfg config.Config, consumer directContextConsumer) error {
	if !cfg.Server.ManualConsume.Enabled {
		return nil
	}
	if mux == nil {
		return fmt.Errorf("manual consumer HTTP mux is required")
	}
	if consumer == nil {
		return fmt.Errorf("manual Context consumer is required")
	}
	timeout, err := time.ParseDuration(cfg.Server.ManualConsume.Timeout)
	if err != nil || timeout <= 0 {
		return fmt.Errorf("manual consumer timeout is invalid")
	}
	handler := &manualConsumerHandler{
		config:   cfg.Server.ManualConsume,
		topic:    strings.TrimSpace(cfg.Modules.Context.Consumer.FileTopic),
		timeout:  timeout,
		consumer: consumer,
	}
	mux.Handle(strings.TrimSpace(cfg.Server.ManualConsume.Path), handler)
	return nil
}

func (h *manualConsumerHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		response.Header().Set("Allow", http.MethodPost)
		writeJSONError(response, http.StatusMethodNotAllowed, "method_not_allowed", "only POST is supported")
		return
	}
	if !authorizedBearer(request.Header.Get("Authorization"), h.config.Token) {
		response.Header().Set("WWW-Authenticate", `Bearer realm="data-platform-dev"`)
		writeJSONError(response, http.StatusUnauthorized, "unauthorized", "a valid dev consumer token is required")
		return
	}
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSONError(response, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
		return
	}

	request.Body = http.MaxBytesReader(response, request.Body, h.config.MaxBodyBytes)
	data, err := io.ReadAll(request.Body)
	if err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeJSONError(response, http.StatusRequestEntityTooLarge, "payload_too_large", "event exceeds the configured request limit")
			return
		}
		writeJSONError(response, http.StatusBadRequest, "read_failed", "event body could not be read")
		return
	}

	processRequest, decodeErr := contextconsumer.DecodeProcessRequest(data)
	key := strings.TrimSpace(request.Header.Get("X-Kafka-Key"))
	if key == "" && decodeErr == nil {
		key = strings.Join([]string{
			processRequest.Ref.NamespaceID,
			string(processRequest.Ref.ObjectType),
			processRequest.Ref.ObjectID,
		}, ":")
	}
	delivery := messagequeue.NewDeliveryWithMetadata(
		h.topic,
		[]byte(key),
		data,
		[]messagequeue.Header{{Key: "gateai-data-consume-source", Value: []byte("manual-dev-http")}},
		func() error { return nil },
		func(cause error) error { return cause },
	)

	consumeContext, cancel := context.WithTimeout(request.Context(), h.timeout)
	defer cancel()
	outcome, err := h.consumer.ConsumeDelivery(consumeContext, delivery, contextconsumer.ManualStreamName)
	if err != nil {
		log.Printf("manual Context delivery failed: source_topic=%q key=%q event_id=%q trace_id=%q object_type=%q object_id=%q error=%v",
			h.topic, key, processRequest.EventID, processRequest.TraceID,
			processRequest.Ref.ObjectType, processRequest.Ref.ObjectID, err)
		status := http.StatusServiceUnavailable
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(consumeContext.Err(), context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		writeJSONError(response, status, "consumer_failed", "event could not be completed by the Context consumer")
		return
	}

	log.Printf("manual Context delivery handled: outcome=%q source_topic=%q key=%q event_id=%q trace_id=%q object_type=%q object_id=%q",
		outcome, h.topic, key, processRequest.EventID, processRequest.TraceID,
		processRequest.Ref.ObjectType, processRequest.Ref.ObjectID)
	writeJSON(response, http.StatusOK, manualConsumeResponse{
		Handled: true, Outcome: outcome, Stream: contextconsumer.ManualStreamName,
		SourceTopic: h.topic, Key: key,
		EventID: processRequest.EventID, TraceID: processRequest.TraceID,
		ObjectType: string(processRequest.Ref.ObjectType), ObjectID: processRequest.Ref.ObjectID,
	})
}

func authorizedBearer(authorization, expected string) bool {
	parts := strings.Fields(authorization)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return false
	}
	actual := []byte(parts[1])
	wanted := []byte(strings.TrimSpace(expected))
	return len(actual) == len(wanted) && subtle.ConstantTimeCompare(actual, wanted) == 1
}

func writeJSONError(response http.ResponseWriter, status int, code, message string) {
	writeJSON(response, status, map[string]string{"code": code, "message": message})
}

func writeJSON(response http.ResponseWriter, status int, payload any) {
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(payload)
}
