package supervisor

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRestartGuardRejectsActiveAndBlocksNewDispatch(t *testing.T) {
	s := &Supervisor{maxSlots: 1, active: map[string]*activeExecution{"busy": {}}}
	if s.PrepareRestart(true) == nil {
		t.Fatal("interrupted active run")
	}
	delete(s.active, "busy")
	if err := s.PrepareRestart(true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute(context.Background(), ExecutionRequest{}); !errors.Is(err, ErrNoCapacity) {
		t.Fatal(err)
	}
	if err := s.PrepareRestart(false); err != nil || !s.pausedUntil.IsZero() {
		t.Fatal("resume failed")
	}
	s.pausedUntil = time.Now().Add(-time.Second)
	if _, err := s.Execute(context.Background(), ExecutionRequest{}); errors.Is(err, ErrNoCapacity) {
		t.Fatal("expired lease blocked execution")
	}
}
