/**
 * @file packages/local-conversation-contract/protocol/payloads.go
 * @module local-conversation-contract/protocol
 * @description Platform WebSocket v1 的共享 hello、heartbeat、dispatch、event、ACK 与 capability payload。
 * @owner Snow-Web3-BE
 */
package protocol

import (
	"encoding/json"
	"fmt"
)

type RunPresence struct {
	RunID           string `json:"run_id"`
	ConversationID  string `json:"conversation_id,omitempty"`
	ExecutionBootID string `json:"execution_boot_id,omitempty"`
	LocalState      string `json:"local_state"`
	LastLocalSeq    int64  `json:"last_local_seq"`
	LastAckedSeq    int64  `json:"last_acked_seq"`
}

type OrphanedRun struct {
	RunID           string `json:"run_id"`
	ExecutionBootID string `json:"execution_boot_id"`
	Reason          string `json:"reason"`
}

type OutboxRange struct {
	RunID    string `json:"run_id"`
	FirstSeq int64  `json:"first_seq"`
	LastSeq  int64  `json:"last_seq"`
}

type HelloPayload struct {
	GatewayVersion   string        `json:"gateway_version"`
	ProtocolVersions []int         `json:"protocol_versions"`
	Capabilities     []string      `json:"capabilities"`
	Platform         string        `json:"platform"`
	Arch             string        `json:"arch"`
	MaxSlots         int           `json:"max_slots"`
	AvailableSlots   int           `json:"available_slots"`
	ActiveRuns       []RunPresence `json:"active_runs"`
	OrphanedRuns     []OrphanedRun `json:"orphaned_runs"`
	Outbox           []OutboxRange `json:"outbox"`
}

type RunReconcile struct {
	RunID               string `json:"run_id"`
	PersistedThroughSeq int64  `json:"persisted_through_seq"`
	PlatformStatus      string `json:"platform_status"`
}

type HelloAckPayload struct {
	Capabilities        []string       `json:"capabilities,omitempty"`
	ServerTime          RFC3339Time    `json:"server_time"`
	HeartbeatIntervalMS int            `json:"heartbeat_interval_ms"`
	ConnectionTimeoutMS int            `json:"connection_timeout_ms"`
	MaxEventBatchCount  int            `json:"max_event_batch_count"`
	MaxEventBatchBytes  int            `json:"max_event_batch_bytes"`
	RunReconcile        []RunReconcile `json:"run_reconcile"`
}

type HeartbeatPayload struct {
	AvailableSlots         int           `json:"available_slots"`
	ActiveRuns             []RunPresence `json:"active_runs"`
	AcceptedRunIDs         []string      `json:"accepted_run_ids"`
	ProviderHealthRevision int64         `json:"provider_health_revision"`
}

type Model struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	IsDefault bool   `json:"is_default"`
}

// NativeAuthentication describes the local CLI account, independently of managed setup.
// Never include account identifiers, credentials, or raw command output.
type NativeAuthentication struct {
	State     string      `json:"state"`
	CheckedAt RFC3339Time `json:"checked_at"`
	ErrorCode string      `json:"error_code,omitempty"`
}

type ProviderCapability struct {
	Authentication     *NativeAuthentication `json:"authentication,omitempty"`
	Setup              *ProviderSetupSummary `json:"setup,omitempty"`
	PermissionModes    []string              `json:"permission_modes,omitempty"`
	Provider           string                `json:"provider"`
	Installed          bool                  `json:"installed"`
	Available          bool                  `json:"available"`
	ExecutablePathHash string                `json:"executable_path_hash,omitempty"`
	Version            string                `json:"version,omitempty"`
	Protocol           string                `json:"protocol,omitempty"`
	SupportsResume     bool                  `json:"supports_resume"`
	SupportsModelList  bool                  `json:"supports_model_list"`
	Models             []Model               `json:"models"`
	ModelCatalogSource string                `json:"model_catalog_source"`
	ProbeErrorCode     *string               `json:"probe_error_code"`
}

type CapabilityReportPayload struct {
	Revision  int64                `json:"revision"`
	ProbedAt  RFC3339Time          `json:"probed_at"`
	Providers []ProviderCapability `json:"providers"`
}

type SkillRef struct {
	PackageObjectID string `json:"package_object_id,omitempty"`
	SkillID         string `json:"skill_id"`
	Version         string `json:"version"`
	Digest          string `json:"digest"`
	Source          string `json:"source"`
}

type SkillResolvePayload struct {
	PackageObjectID string `json:"package_object_id,omitempty"`
	SkillID         string `json:"skill_id"`
	Version         string `json:"version"`
	Digest          string `json:"digest"`
}

type SkillResolveResultPayload struct {
	PackageObjectID string `json:"package_object_id,omitempty"`
	DownloadURL     string `json:"download_url,omitempty"`
	Error           string `json:"error,omitempty"`
	SkillID         string `json:"skill_id"`
	Version         string `json:"version"`
	Digest          string `json:"digest"`
	Content         []byte `json:"content"`
}

type LocalSkillRef struct {
	Name string `json:"name"`
}

type FileRef struct {
	WorkspaceRef string    `json:"workspace_ref"`
	Path         string    `json:"path"`
	Image        *ImageRef `json:"image,omitempty"`
}

type RunDispatchPayload struct {
	WorkflowArtifacts bool            `json:"workflow_artifacts,omitempty"`
	PermissionMode    string          `json:"permission_mode,omitempty"`
	DispatchVersion   int             `json:"dispatch_version"`
	UserID            string          `json:"user_id"`
	Provider          string          `json:"provider"`
	Model             *string         `json:"model"`
	ProviderSessionID *string         `json:"provider_session_id"`
	WorkspaceRef      string          `json:"workspace_ref"`
	Prompt            string          `json:"prompt"`
	HistoryRebuild    json.RawMessage `json:"history_rebuild"`
	AgentSnapshot     json.RawMessage `json:"agent_snapshot"`
	SkillRefs         []SkillRef      `json:"skill_refs"`
	LocalSkillRefs    []LocalSkillRef `json:"local_skill_refs"`
	FileRefs          []FileRef       `json:"file_refs"`
	CreatedAt         RFC3339Time     `json:"created_at"`
}

type RunAcceptedPayload struct {
	DispatchVersion int         `json:"dispatch_version"`
	ExecutionBootID string      `json:"execution_boot_id"`
	AcceptedAt      RFC3339Time `json:"accepted_at"`
	CurrentState    string      `json:"current_state"`
}

type RunRejectedPayload struct {
	Code      ErrorCode `json:"code"`
	Message   string    `json:"message"`
	Retryable bool      `json:"retryable"`
}

type EventType string
type EventName string

const (
	EventLifecycle       EventType = "lifecycle"
	EventProviderSession EventType = "provider_session"
	EventText            EventType = "text"
	EventThinking        EventType = "thinking"
	EventToolUse         EventType = "tool_use"
	EventToolResult      EventType = "tool_result"
	EventUsage           EventType = "usage"
	EventError           EventType = "error"
	EventDiagnostic      EventType = "diagnostic"

	EventRunStarted             EventName = "run.started"
	EventRunStopping            EventName = "run.stopping"
	EventRunCompleted           EventName = "run.completed"
	EventRunFailed              EventName = "run.failed"
	EventRunStopped             EventName = "run.stopped"
	EventProviderSessionUpdated EventName = "provider_session.updated"
	EventTextDelta              EventName = "text.delta"
	EventThinkingDelta          EventName = "thinking.delta"
	EventToolUseStarted         EventName = "tool_use.started"
	EventToolResultCompleted    EventName = "tool_result.completed"
	EventUsageUpdated           EventName = "usage.updated"
	EventAdapterError           EventName = "adapter.error"
	EventAdapterUnknown         EventName = "adapter.unknown_event"
)

type RunEvent struct {
	Seq             int64           `json:"seq"`
	EventType       EventType       `json:"event_type"`
	Name            EventName       `json:"name"`
	ExecutionBootID string          `json:"execution_boot_id"`
	EmittedAt       RFC3339Time     `json:"emitted_at"`
	Data            json.RawMessage `json:"data"`
}

type RunEventsPayload struct {
	Events []RunEvent `json:"events"`
}

type RunEventsAckPayload struct {
	PersistedThroughSeq int64  `json:"persisted_through_seq"`
	PlatformStatus      string `json:"platform_status"`
}

func ValidateRunEvents(events []RunEvent) error {
	if len(events) == 0 || len(events) > MaxEventBatchCount {
		return fmt.Errorf("event count %d outside 1..%d", len(events), MaxEventBatchCount)
	}
	for i := range events {
		if events[i].Seq <= 0 {
			return fmt.Errorf("event seq must be positive")
		}
		if i > 0 && events[i].Seq != events[i-1].Seq+1 {
			return fmt.Errorf("event seq %d does not follow %d", events[i].Seq, events[i-1].Seq)
		}
	}
	data, err := json.Marshal(RunEventsPayload{Events: events})
	if err != nil {
		return err
	}
	if len(data) > MaxEventBatchBytes {
		return fmt.Errorf("event batch %d exceeds %d bytes", len(data), MaxEventBatchBytes)
	}
	return nil
}
