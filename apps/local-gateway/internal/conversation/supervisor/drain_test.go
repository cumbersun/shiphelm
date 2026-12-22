package supervisor

import (
	"context"
	"errors"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"testing"
)

func TestDrainFinishesAcceptedRunAndBlocksNewRuns(t *testing.T) {
	a := newFakeAdapter()
	s, db := newSupervisor(t, 2, a)
	if _, err := s.Execute(context.Background(), request("old", "one")); err != nil {
		t.Fatal(err)
	}
	if s.Drain(true) == nil {
		t.Fatal("active run not protected")
	}
	if s.AvailableSlots() != 0 {
		t.Fatal("draining gateway advertises capacity")
	}
	if _, err := s.Execute(context.Background(), request("new", "two")); !errors.Is(err, ErrNoCapacity) {
		t.Fatalf("admitted new run: %v", err)
	}
	a.results <- provider.RunResult{FinalText: "done"}
	waitTerminal(t, db, "old", store.StateCompleted)
	if err := s.Drain(true); err != nil {
		t.Fatal(err)
	}
	if err := s.PrepareRestart(false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute(context.Background(), request("new", "two")); err != nil {
		t.Fatal(err)
	}
	a.results <- provider.RunResult{FinalText: "done"}
	waitTerminal(t, db, "new", store.StateCompleted)
}
