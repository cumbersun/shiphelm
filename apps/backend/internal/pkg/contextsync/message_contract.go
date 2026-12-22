package contextsync

import (
	"encoding/json"
	"time"
)

const (
	syncFileModule          = "context"
	syncFileEventType       = "sync_file"
	syncFileSchemaVersion   = 1
	syncFileModeObjectDirty = "OBJECT_DIRTY"
)

// syncFileEnvelope and syncFilePayload are the API-owned producer view of the
// Kafka wire contract. The Data Platform service owns its consumer types.
type syncFileEnvelope struct {
	EventID       string          `json:"event_id"`
	Module        string          `json:"module"`
	EventType     string          `json:"event_type"`
	NamespaceID   string          `json:"namespace_id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	SchemaVersion int             `json:"schema_version"`
	Payload       json.RawMessage `json:"payload"`
}

type syncFilePayload struct {
	SyncMode   string `json:"sync_mode"`
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
}

func isSyncFileObjectType(objectType string) bool {
	return objectType == "task_artifact" || objectType == "requirement_asset" || objectType == "activity_attachment"
}
