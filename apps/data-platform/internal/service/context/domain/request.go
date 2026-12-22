package domain

import (
	"fmt"
	"strings"

	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type Trigger string

const (
	TriggerRealtime   Trigger = "REALTIME"
	TriggerRetry      Trigger = "RETRY"
	TriggerHistorical Trigger = "HISTORICAL_SYNC"
	TriggerReconcile  Trigger = "RECONCILE"
)

type ObjectRef struct {
	NamespaceID string
	SyncMode    contextv1.SyncMode
	ObjectType  contextv1.ObjectType
	ObjectID    string
}

func (r ObjectRef) Validate() error {
	payload := contextv1.Payload{
		SyncMode:   r.SyncMode,
		ObjectType: r.ObjectType,
		ObjectID:   r.ObjectID,
	}
	if strings.TrimSpace(r.NamespaceID) == "" {
		return fmt.Errorf("namespace_id is required")
	}
	return payload.Validate()
}

type ProcessRequest struct {
	Ref            ObjectRef
	Trigger        Trigger
	EventID        string
	TraceID        string
	RetryCount     int
	BackfillJobID  string
	ReconcileRunID string
}

func (r ProcessRequest) Validate() error {
	if err := r.Ref.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.EventID) == "" {
		return fmt.Errorf("event_id is required")
	}
	switch r.Trigger {
	case TriggerRealtime, TriggerRetry, TriggerHistorical, TriggerReconcile:
	default:
		return fmt.Errorf("unsupported trigger %q", r.Trigger)
	}
	if r.RetryCount < 0 {
		return fmt.Errorf("retry_count cannot be negative")
	}
	return nil
}
