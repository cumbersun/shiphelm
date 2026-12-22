/**
 * @file packages/local-conversation-contract/protocol/envelope.go
 * @module local-conversation-contract/protocol
 * @description Platform WebSocket v1 的共享 envelope、时间编码、消息类型与基础校验，供 Backend 和 Gateway 共同依赖。
 * @owner Snow-Web3-BE
 */
package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	Version1           = 1
	MaxFrameBytes      = 1 << 20
	MaxEventBatchCount = 100
	MaxEventBatchBytes = 512 << 10
	MaxContentBytes    = 256 << 10
)

type MessageType string

const (
	TypeHello              MessageType = "hello"
	TypeHelloAck           MessageType = "hello.ack"
	TypeHeartbeat          MessageType = "heartbeat"
	TypeHeartbeatAck       MessageType = "heartbeat.ack"
	TypeCapabilityReport   MessageType = "capability.report"
	TypeCapabilityRefresh  MessageType = "capability.refresh"
	TypeRunDispatch        MessageType = "run.dispatch"
	TypeRunAccepted        MessageType = "run.accepted"
	TypeRunRejected        MessageType = "run.rejected"
	TypeRunEvents          MessageType = "run.events"
	TypeRunEventsAck       MessageType = "run.events.ack"
	TypeRunStop            MessageType = "run.stop"
	TypeSkillResolve       MessageType = "skill.resolve"
	TypeSkillResolveResult MessageType = "skill.resolve.result"
	TypeProtocolError      MessageType = "protocol.error"
)

// RFC3339Time encodes all protocol timestamps as RFC3339Nano UTC strings.
type RFC3339Time struct{ time.Time }

func (t RFC3339Time) MarshalJSON() ([]byte, error) {
	if t.Time.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(t.UTC().Format(time.RFC3339Nano))
}

func (t *RFC3339Time) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		t.Time = time.Time{}
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return err
	}
	t.Time = parsed.UTC()
	return nil
}

// Envelope is the only top-level Platform WebSocket v1 wire shape.
type Envelope struct {
	Version        int             `json:"version"`
	Type           MessageType     `json:"type"`
	RequestID      string          `json:"request_id"`
	GatewayID      string          `json:"gateway_id,omitempty"`
	BootID         string          `json:"boot_id,omitempty"`
	ConnectionID   string          `json:"connection_id,omitempty"`
	SentAt         RFC3339Time     `json:"sent_at"`
	ConversationID string          `json:"conversation_id,omitempty"`
	RunID          string          `json:"run_id,omitempty"`
	Payload        json.RawMessage `json:"payload"`
}

func NewGatewayEnvelope(messageType MessageType, requestID, gatewayID, bootID, connectionID string, sentAt time.Time, payload any) (Envelope, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("marshal %s payload: %w", messageType, err)
	}
	envelope := Envelope{Version: Version1, Type: messageType, RequestID: requestID, GatewayID: gatewayID, BootID: bootID, ConnectionID: connectionID, SentAt: RFC3339Time{Time: sentAt.UTC()}, Payload: data}
	if err := envelope.ValidateGatewayFrame(); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

func (e Envelope) ValidateGatewayFrame() error {
	if e.Version != Version1 {
		return fmt.Errorf("protocol version %d: %w", e.Version, ErrValidation)
	}
	if e.Type == "" || e.RequestID == "" || e.GatewayID == "" || e.BootID == "" || e.SentAt.Time.IsZero() || e.Payload == nil {
		return ErrValidation
	}
	if e.Type != TypeHello && e.ConnectionID == "" {
		return fmt.Errorf("connection_id required for %s: %w", e.Type, ErrValidation)
	}
	return nil
}

var ErrValidation = errors.New("invalid platform websocket frame")
