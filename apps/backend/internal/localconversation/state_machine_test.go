/**
 * @file apps/backend/internal/localconversation/state_machine_test.go
 * @module backend/local-conversation
 * @description TDD 冻结 Run 完整状态机、终态不可覆盖与 active 状态集合。
 * @owner Snow-Web3-BE
 */
package localconversation

import "testing"

func TestRunStateMachine(t *testing.T) {
	allowed := map[RunStatus][]RunStatus{
		RunQueued:             {RunDispatched, RunCancelled, RunFailed},
		RunDispatched:         {RunRunning, RunFailed, RunInterrupted},
		RunRunning:            {RunStopping, RunCompleted, RunFailed, RunStopped, RunRunningUnconfirmed},
		RunRunningUnconfirmed: {RunRunning, RunStopping, RunCompleted, RunFailed, RunStopped, RunInterrupted},
		RunStopping:           {RunStopped, RunRunningUnconfirmed},
	}
	for from, targets := range allowed {
		for _, to := range targets {
			if err := ValidateTransition(from, to); err != nil {
				t.Errorf("%s -> %s rejected: %v", from, to, err)
			}
		}
	}

	for _, terminal := range []RunStatus{RunCompleted, RunFailed, RunStopped, RunCancelled, RunInterrupted} {
		if !terminal.Terminal() {
			t.Errorf("%s must be terminal", terminal)
		}
		if err := ValidateTransition(terminal, RunRunning); err == nil {
			t.Errorf("terminal %s must not transition", terminal)
		}
	}

	for _, active := range []RunStatus{RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping} {
		if !active.Active() {
			t.Errorf("%s must occupy the conversation active slot", active)
		}
	}
	if RunQueued.Active() {
		t.Fatal("queued must not occupy the active slot")
	}
}

func TestInvalidTransitionsFailClosed(t *testing.T) {
	for _, pair := range [][2]RunStatus{
		{RunQueued, RunRunning},
		{RunDispatched, RunCompleted},
		{RunStopping, RunCompleted},
		{RunRunningUnconfirmed, RunQueued},
	} {
		if err := ValidateTransition(pair[0], pair[1]); err == nil {
			t.Errorf("expected %s -> %s to fail", pair[0], pair[1])
		}
	}
}
