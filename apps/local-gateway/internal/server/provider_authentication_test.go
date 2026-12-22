package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/providersetup"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestNativeAuthenticationRefresh(t *testing.T) {
	caps := []protocol.ProviderCapability{{Provider: "codex", Installed: true}, {Provider: "cursor", Installed: true}, {Provider: "claude", Installed: true}, {Provider: "absent"}}
	calls := make(chan string, 3)
	got := probeNativeAuthentication(context.Background(), caps, func(_ context.Context, name string) (providersetup.Authentication, error) {
		calls <- name
		if name == "claude" {
			return providersetup.Authentication{State: "authenticated"}, errors.New("secret raw output")
		}
		if name == "cursor" {
			return providersetup.Authentication{State: "login_required"}, nil
		}
		return providersetup.Authentication{State: "authenticated"}, nil
	})
	if len(calls) != 3 {
		t.Fatalf("checks=%d", len(calls))
	}
	if got[0].Authentication.State != "authenticated" || got[1].Authentication.State != "login_required" || got[2].Authentication.State != "unknown" || got[3].Authentication.State != "not_installed" {
		t.Fatalf("incorrect states: %+v", got)
	}
	body, err := json.Marshal(got)
	if err != nil || strings.Contains(string(body), "secret") || !strings.Contains(string(body), `"authentication"`) {
		t.Fatalf("unsafe contract: %s %v", body, err)
	}
	var decoded []protocol.ProviderCapability
	if err := json.Unmarshal(body, &decoded); err != nil || decoded[0].Authentication == nil || decoded[0].Authentication.State != "authenticated" {
		t.Fatalf("authentication contract did not round-trip: %v", err)
	}
	// A new failed check must replace a previous success, not preserve stale authentication.
	got = probeNativeAuthentication(context.Background(), got[:1], func(context.Context, string) (providersetup.Authentication, error) {
		return providersetup.Authentication{}, context.DeadlineExceeded
	})
	if got[0].Authentication.State != "unknown" || got[0].Authentication.ErrorCode != "auth_probe_failed" {
		t.Fatal("stale success retained")
	}
}

// Opt in only for a read-only smoke check of the current computer. Never log CLI output.
func TestNativeAuthenticationLocalSmoke(t *testing.T) {
	if os.Getenv("CODRIVER_TEST_NATIVE_AUTH") != "1" {
		t.Skip("opt-in local authentication check")
	}
	for _, name := range []string{"codex", "cursor", "claude"} {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		result, err := nativeCLIStatus(ctx, name)
		cancel()
		if err != nil {
			t.Errorf("%s detection failed: %T", name, err)
			continue
		}
		state := "not_installed"
		if result.Authentication != nil {
			state = result.Authentication.State
		}
		t.Logf("provider=%s installed=%t state=%s elapsed=%s", name, result.Installed, state, time.Since(start))
	}
}
