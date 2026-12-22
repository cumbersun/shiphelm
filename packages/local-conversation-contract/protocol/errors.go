/**
 * @file packages/local-conversation-contract/protocol/errors.go
 * @module local-conversation-contract/protocol
 * @description 冻结 Platform WebSocket、Run 拒绝与状态机共用的机器错误码。
 * @owner Snow-Web3-BE
 */
package protocol

type ErrorCode string

const (
	ErrInvalidPayload             ErrorCode = "invalid_payload"
	ErrUnsupportedMessage         ErrorCode = "protocol.unsupported_message"
	ErrEventPayloadConflict       ErrorCode = "event_payload_conflict"
	ErrInvalidRunTransition       ErrorCode = "invalid_run_transition"
	ErrDuplicateConflict          ErrorCode = "duplicate_conflict"
	ErrNoCapacity                 ErrorCode = "no_capacity"
	ErrProviderSetupBusy          ErrorCode = "provider_setup_busy"
	ErrProviderUnavailable        ErrorCode = "provider_unavailable"
	ErrUnsupportedProviderVersion ErrorCode = "unsupported_provider_version"
	ErrModelUnavailable           ErrorCode = "model_unavailable"
	ErrWorkspaceUnavailable       ErrorCode = "workspace_unavailable"
	ErrSkillResolutionFailed      ErrorCode = "skill_resolution_failed"
	ErrLocalStoreUnhealthy        ErrorCode = "local_store_unhealthy"
	ErrInvalidDispatch            ErrorCode = "invalid_dispatch"
	ErrAlreadyTerminal            ErrorCode = "already_terminal"
	ErrStaleConnection            ErrorCode = "stale_connection"
)

var validErrorCodes = map[ErrorCode]struct{}{
	ErrInvalidPayload: {}, ErrUnsupportedMessage: {}, ErrEventPayloadConflict: {}, ErrInvalidRunTransition: {},
	ErrDuplicateConflict: {}, ErrNoCapacity: {}, ErrProviderSetupBusy: {}, ErrProviderUnavailable: {}, ErrUnsupportedProviderVersion: {},
	ErrModelUnavailable: {}, ErrWorkspaceUnavailable: {}, ErrSkillResolutionFailed: {}, ErrLocalStoreUnhealthy: {},
	ErrInvalidDispatch: {}, ErrAlreadyTerminal: {}, ErrStaleConnection: {},
}

func (c ErrorCode) Valid() bool {
	_, ok := validErrorCodes[c]
	return ok
}

type ProtocolErrorPayload struct {
	Code      ErrorCode `json:"code"`
	Message   string    `json:"message"`
	Retryable bool      `json:"retryable"`
}
