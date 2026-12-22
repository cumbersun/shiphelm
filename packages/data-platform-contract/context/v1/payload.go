package contextv1

import (
	"fmt"
	"strings"

	contract "gateai_aicp/packages/data-platform-contract"
)

const (
	ModuleContext     = "context"
	EventTypeSyncFile = "sync_file"
	SchemaVersion     = 1
)

type SyncMode string

const (
	SyncModeObjectDirty SyncMode = "OBJECT_DIRTY"
)

type Payload struct {
	SyncMode      SyncMode   `json:"sync_mode"`
	ObjectType    ObjectType `json:"object_type"`
	ObjectID      string     `json:"object_id"`
	RetryCount    int        `json:"retry_count,omitempty"`
	FailedStage   string     `json:"failed_stage,omitempty"`
	LastErrorCode string     `json:"last_error_code,omitempty"`
}

func (p Payload) Validate() error {
	if p.SyncMode != SyncModeObjectDirty {
		return fmt.Errorf("%w: unsupported sync_mode %q", contract.ErrInvalidPayload, p.SyncMode)
	}
	if !p.ObjectType.Valid() {
		return fmt.Errorf("%w: unsupported object_type %q", contract.ErrInvalidPayload, p.ObjectType)
	}
	if strings.TrimSpace(p.ObjectID) == "" {
		return fmt.Errorf("%w: object_id is required", contract.ErrInvalidPayload)
	}
	if p.RetryCount < 0 {
		return fmt.Errorf("%w: retry_count cannot be negative", contract.ErrInvalidPayload)
	}
	return nil
}
