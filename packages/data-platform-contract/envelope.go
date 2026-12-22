package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidEnvelope = errors.New("invalid data platform envelope")
	ErrInvalidPayload  = errors.New("invalid data platform payload")
)

// Envelope is the common transport contract shared by Codrive producers and
// Data Platform consumers. Module-specific payloads are versioned separately.
type Envelope struct {
	EventID       string          `json:"event_id"`
	Module        string          `json:"module"`
	EventType     string          `json:"event_type"`
	NamespaceID   string          `json:"namespace_id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	SchemaVersion int             `json:"schema_version"`
	TraceID       string          `json:"trace_id,omitempty"`
	Payload       json.RawMessage `json:"payload"`
}

func (e Envelope) Validate() error {
	switch {
	case strings.TrimSpace(e.EventID) == "":
		return fmt.Errorf("%w: event_id is required", ErrInvalidEnvelope)
	case strings.TrimSpace(e.Module) == "":
		return fmt.Errorf("%w: module is required", ErrInvalidEnvelope)
	case strings.TrimSpace(e.EventType) == "":
		return fmt.Errorf("%w: event_type is required", ErrInvalidEnvelope)
	case strings.TrimSpace(e.NamespaceID) == "":
		return fmt.Errorf("%w: namespace_id is required", ErrInvalidEnvelope)
	case e.OccurredAt.IsZero():
		return fmt.Errorf("%w: occurred_at is required", ErrInvalidEnvelope)
	case e.SchemaVersion <= 0:
		return fmt.Errorf("%w: schema_version must be positive", ErrInvalidEnvelope)
	case len(e.Payload) == 0 || !json.Valid(e.Payload):
		return fmt.Errorf("%w: payload must be valid JSON", ErrInvalidEnvelope)
	default:
		return nil
	}
}

func Decode(data []byte) (Envelope, error) {
	var envelope Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return Envelope{}, fmt.Errorf("%w: %v", ErrInvalidEnvelope, err)
	}
	if err := envelope.Validate(); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

func DecodePayload[T any](envelope Envelope) (T, error) {
	var payload T
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return payload, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	return payload, nil
}
