/**
 * @file packages/local-conversation-contract/protocol/envelope_test.go
 * @module local-conversation-contract/protocol
 * @description 冻结 Platform WebSocket v1 envelope、错误码和累计 ACK JSON 契约。
 * @owner Snow-Web3-BE
 */
package protocol

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEnvelopeRoundTripUsesSnakeCase(t *testing.T) {
	now := time.Date(2026, 9, 28, 6, 0, 0, 123456000, time.UTC)
	envelope, err := NewGatewayEnvelope(TypeHeartbeat, "request-1", "gateway-1", "boot-1", "connection-1", now, HeartbeatPayload{AvailableSlots: 3})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":1,"type":"heartbeat","request_id":"request-1","gateway_id":"gateway-1","boot_id":"boot-1","connection_id":"connection-1","sent_at":"2026-09-28T06:00:00.123456Z","payload":{"available_slots":3,"active_runs":null,"accepted_run_ids":null,"provider_health_revision":0}}`
	if string(data) != want {
		t.Fatalf("json = %s, want %s", data, want)
	}
}

func TestHelloMayOmitConnectionIDButBusinessFramesMayNot(t *testing.T) {
	hello := Envelope{Version: Version1, Type: TypeHello, RequestID: "r", GatewayID: "g", BootID: "b", SentAt: RFC3339Time{Time: time.Now().UTC()}, Payload: json.RawMessage(`{}`)}
	if err := hello.ValidateGatewayFrame(); err != nil {
		t.Fatalf("hello rejected: %v", err)
	}
	heartbeat := hello
	heartbeat.Type = TypeHeartbeat
	if err := heartbeat.ValidateGatewayFrame(); err == nil {
		t.Fatal("heartbeat without connection_id must fail")
	}
}

func TestRunEventsLimitsAndSequence(t *testing.T) {
	events := make([]RunEvent, MaxEventBatchCount)
	for i := range events {
		events[i] = RunEvent{Seq: int64(i + 1), EventType: EventText, Name: EventTextDelta, ExecutionBootID: "boot", EmittedAt: RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(`{"content":"x"}`)}
	}
	if err := ValidateRunEvents(events); err != nil {
		t.Fatal(err)
	}
	events = append(events, RunEvent{Seq: 101})
	if err := ValidateRunEvents(events); err == nil {
		t.Fatal("expected batch size error")
	}
	events = []RunEvent{{Seq: 1}, {Seq: 3}}
	if err := ValidateRunEvents(events); err == nil {
		t.Fatal("expected non-contiguous sequence error")
	}
}

func TestFrozenErrorCodes(t *testing.T) {
	for _, code := range []ErrorCode{
		ErrInvalidPayload,
		ErrUnsupportedMessage,
		ErrEventPayloadConflict,
		ErrInvalidRunTransition,
		ErrDuplicateConflict,
		ErrNoCapacity,
		ErrProviderUnavailable,
		ErrUnsupportedProviderVersion,
		ErrModelUnavailable,
		ErrWorkspaceUnavailable,
		ErrSkillResolutionFailed,
		ErrLocalStoreUnhealthy,
		ErrInvalidDispatch,
	} {
		if !code.Valid() {
			t.Errorf("frozen error code %q not valid", code)
		}
	}
}

func TestFixtureDecode(t *testing.T) {
	for _, name := range []string{"hello", "run-dispatch", "run-events", "run-events-ack", "protocol-error"} {
		data, err := Fixture(name)
		if err != nil {
			t.Fatal(err)
		}
		var envelope Envelope
		if err := json.Unmarshal(data, &envelope); err != nil {
			t.Fatalf("fixture %s: %v", name, err)
		}
		if envelope.Version != Version1 || envelope.Type == "" {
			t.Fatalf("invalid fixture %s: %+v", name, envelope)
		}
	}
}
