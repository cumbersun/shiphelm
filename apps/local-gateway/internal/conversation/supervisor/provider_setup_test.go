package supervisor

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestProviderSetupProtectsRunningConversationsAndOtherProviders(t *testing.T) {
	a := newFakeAdapter()
	s, db := newSupervisor(t, 3, a)
	if _, err := s.Execute(context.Background(), request("existing", "one")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcquireProviderSetup("cursor"); err == nil {
		t.Fatal("setup acquired while Cursor is running")
	}
	release, err := s.AcquireProviderSetup("codex")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if s.PrepareRestart(true) == nil || s.Drain(true) == nil {
		t.Fatal("maintenance ignored active setup")
	}
	// A failed maintenance attempt must be explicitly resumed before dispatch.
	_ = s.PrepareRestart(false)
	if _, err = s.Execute(context.Background(), request("other", "two")); err != nil {
		t.Fatalf("unrelated provider blocked: %v", err)
	}
	blocked := request("blocked", "three")
	blocked.Input.Provider = provider.Codex
	blocked.Dispatch.Provider = "codex"
	if _, err = s.Execute(context.Background(), blocked); !errors.Is(err, ErrProviderSetupBusy) {
		t.Fatalf("setup dispatch=%v", err)
	}
	if _, err = s.AcquireProviderSetup("codex"); err == nil {
		t.Fatal("second writer admitted")
	}
	a.results <- provider.RunResult{FinalText: "done"}
	a.results <- provider.RunResult{FinalText: "done"}
	for _, id := range []string{"existing", "other"} {
		waitTerminal(t, db, id, store.StateCompleted)
	}
	release()
	release()
	if err = s.PrepareRestart(true); err != nil {
		t.Fatal(err)
	}
}
