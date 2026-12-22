/**
 * @file apps/backend/internal/localconversation/state_machine.go
 * @module backend/local-conversation
 * @description 实现冻结的 Conversation Run 状态机、终态和会话 active-slot 判定。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"errors"
	"fmt"
)

type RunStatus string

const (
	RunQueued             RunStatus = "queued"
	RunDispatched         RunStatus = "dispatched"
	RunRunning            RunStatus = "running"
	RunRunningUnconfirmed RunStatus = "running_unconfirmed"
	RunStopping           RunStatus = "stopping"
	RunCompleted          RunStatus = "completed"
	RunFailed             RunStatus = "failed"
	RunStopped            RunStatus = "stopped"
	RunCancelled          RunStatus = "cancelled"
	RunInterrupted        RunStatus = "interrupted"
)

var ErrInvalidRunTransition = errors.New("invalid run transition")

var legalTransitions = map[RunStatus]map[RunStatus]struct{}{
	RunQueued:             setOf(RunDispatched, RunCancelled, RunFailed),
	RunDispatched:         setOf(RunRunning, RunFailed, RunInterrupted),
	RunRunning:            setOf(RunStopping, RunCompleted, RunFailed, RunStopped, RunRunningUnconfirmed),
	RunRunningUnconfirmed: setOf(RunRunning, RunStopping, RunCompleted, RunFailed, RunStopped, RunInterrupted),
	RunStopping:           setOf(RunStopped, RunRunningUnconfirmed),
}

func setOf(statuses ...RunStatus) map[RunStatus]struct{} {
	result := make(map[RunStatus]struct{}, len(statuses))
	for _, status := range statuses {
		result[status] = struct{}{}
	}
	return result
}

func ValidateTransition(from, to RunStatus) error {
	if _, ok := legalTransitions[from][to]; !ok {
		return fmt.Errorf("%s -> %s: %w", from, to, ErrInvalidRunTransition)
	}
	return nil
}

func (s RunStatus) Terminal() bool {
	switch s {
	case RunCompleted, RunFailed, RunStopped, RunCancelled, RunInterrupted:
		return true
	default:
		return false
	}
}

func (s RunStatus) Active() bool {
	switch s {
	case RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping:
		return true
	default:
		return false
	}
}
