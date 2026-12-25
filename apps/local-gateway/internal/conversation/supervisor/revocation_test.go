package supervisor

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestSupervisorRevokeRejectsNewTasksAndReportsZeroSlots(t *testing.T) {
	ctx := context.Background()
	durable, err := store.Open(ctx, filepath.Join(t.TempDir(), "revocation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()

	sup, err := New(durable, 4, map[provider.Name]provider.ProviderAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	if sup.AvailableSlots() != 4 {
		t.Fatalf("expected 4 slots before revoke, got %d", sup.AvailableSlots())
	}

	revokeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := sup.Revoke(revokeCtx); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if !sup.Revoked() {
		t.Fatal("expected Revoked() == true")
	}
	if sup.AvailableSlots() != 0 {
		t.Fatalf("expected 0 available slots after revoke, got %d", sup.AvailableSlots())
	}

	_, err = sup.Execute(ctx, ExecutionRequest{
		Dispatch: store.DispatchRecord{
			RunID:          "run-after-revoke",
			ConversationID: "conv-1",
			Provider:       string(provider.Codex),
		},
		Input: provider.RunInput{
			Provider: provider.Codex,
			Prompt:   "hello",
		},
	})
	if !errors.Is(err, ErrCredentialsRevoked) {
		t.Fatalf("expected ErrCredentialsRevoked on Execute after Revoke, got %v", err)
	}
}
