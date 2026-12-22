/**
 * @file apps/local-gateway/internal/conversation/store/models.go
 * @module local-gateway/conversation/store
 * @description Gateway SQLite Store 的持久化输入、Run、进程账本和工作区绑定模型。
 * @owner Snow-Web3-BE
 */
package store

import (
	"errors"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

const (
	StateStarting    = "starting"
	StateRunning     = "running"
	StateStopping    = "stopping"
	StateCompleted   = "completed"
	StateFailed      = "failed"
	StateStopped     = "stopped"
	StateInterrupted = "interrupted"
)

var (
	ErrDuplicateConflict = errors.New("duplicate dispatch payload conflict")
	ErrRunNotFound       = errors.New("local run not found")
	ErrStoreClosed       = errors.New("local conversation store closed")
)

type DispatchRecord struct {
	RunID                   string
	ConversationID          string
	DispatchVersion         int
	PayloadSHA256           []byte
	ExecutionBootID         string
	Provider                string
	ProviderSessionIDBefore *string
	WorkspaceRef            *string
}

type AcceptResult struct {
	Duplicate bool
	State     string
}

type ProcessIdentity struct {
	PID                int
	PGID               int
	StartedAt          time.Time
	ExecutableIdentity string
}

type LocalRun struct {
	RunID                   string
	ConversationID          string
	DispatchVersion         int
	PayloadSHA256           []byte
	ExecutionBootID         string
	Provider                string
	ProviderSessionIDBefore *string
	ProviderSessionIDAfter  *string
	WorkspaceRef            *string
	LocalState              string
	NextSeq                 int64
	LastAckedSeq            int64
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

type ActiveRun struct {
	protocol.RunPresence
	PID                *int
	PGID               *int
	ProcessStartedAt   *time.Time
	ExecutableIdentity *string
	WorkspaceRef       *string
	LedgerState        string
}

type WorkspaceBinding struct {
	WorkspaceRef string
	Path         string
	RealPath     string
	DisplayName  string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
