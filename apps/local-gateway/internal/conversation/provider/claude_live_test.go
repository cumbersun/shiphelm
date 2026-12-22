package provider

import (
	"context"
	"os"
	"testing"
	"time"
)

// Explicitly opt in: no user prompt, model inference, tools, or authentication
// changes. This checks the actual CLI control channel and dynamic model catalog.
func TestClaudeLiveHandshakeAndModels(t *testing.T) {
	if os.Getenv("CODRIVER_CLAUDE_PROTOCOL_TEST") != "1" {
		t.Skip("set CODRIVER_CLAUDE_PROTOCOL_TEST=1 for read-only real CLI handshake")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, err := NewAdapter(Claude)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := a.ListModels(ctx)
	if err != nil || catalog.Source != "provider" || len(catalog.Models) == 0 {
		t.Fatalf("catalog=%+v error=%v", catalog, err)
	}
	for _, model := range catalog.Models {
		t.Logf("model=%s label=%s default=%t", model.ID, model.Label, model.IsDefault)
	}
}

// Opt in only on a machine whose Claude credentials are known to be unavailable.
// This sends a minimal prompt in an empty workspace; tool approvals are denied.
func TestClaudeLiveUnauthenticatedSend(t *testing.T) {
	if os.Getenv("CODRIVER_CLAUDE_UNAUTHENTICATED_TEST") != "1" {
		t.Skip("requires an explicitly unauthenticated local Claude CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, err := NewAdapter(Claude)
	if err != nil {
		t.Fatal(err)
	}
	h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "Reply OK only. Do not use tools.", PermissionMode: "ask", RequestApproval: func(context.Context, string, map[string]any) (bool, error) { return false, nil }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := <-h.Done
	if result.Err == nil || result.FailureCode != "provider_authentication_required" || result.CompletionConfirmed {
		t.Fatalf("expected actionable authentication failure, code=%s error=%v", result.FailureCode, result.Err)
	}
	t.Logf("code=%s error=%v", result.FailureCode, result.Err)
}
