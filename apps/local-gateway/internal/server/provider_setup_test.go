package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestDamagedSetupDatabaseKeepsConversationRuntimeAndOtherProvidersAvailable(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".gate-codriver")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "provider-setup-v1.db"), []byte("damaged setup database"), 0600); err != nil {
		t.Fatal(err)
	}
	durable, err := store.Open(context.Background(), filepath.Join(root, "conversation-v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	runner, err := supervisor.New(durable, 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	setup := configureProviderSetup(&config.Config{ProviderSetupProviders: []string{"codex"}, BackendURL: "https://backend.example"}, home, device.Credentials{UserID: "u", GatewayID: "g", DeviceToken: "device"}, runner, func() bool { return true }, nil)
	if setup != nil {
		setup.Close()
		t.Fatal("damaged setup store was advertised")
	}
	if _, err = durable.ActiveRuns(context.Background()); err != nil {
		t.Fatalf("conversation database affected: %v", err)
	}
	release, err := runner.AcquireProviderSetup("cursor")
	if err != nil {
		t.Fatalf("another provider was blocked: %v", err)
	}
	release()
	if _, err = runner.AcquireProviderSetup("codex"); err == nil {
		t.Fatal("unknown setup process ownership was ignored")
	}
}

func TestProviderSetupDefaultOffDoesNotCreateStore(t *testing.T) {
	home := t.TempDir()
	r, err := newProviderSetup(&config.Config{}, home, device.Credentials{}, nil, func() bool { return true }, nil)
	if err != nil || r != nil {
		t.Fatalf("default setup=%v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gate-codriver")); !os.IsNotExist(err) {
		t.Fatal("disabled setup created local state")
	}
}

func TestProviderSetupAdvertisesOnlyConfiguredProvidersWithoutLaunchingCLI(t *testing.T) {
	r, err := newProviderSetup(&config.Config{ProviderSetupProviders: []string{"codex"}, BackendURL: "https://backend.example", ConversationAllowedOrigins: []string{"https://front.example"}}, t.TempDir(), device.Credentials{UserID: "u", GatewayID: "g", DeviceToken: "test"}, nil, func() bool { return true }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	caps := r.Summaries([]protocol.ProviderCapability{{Provider: "codex"}, {Provider: "cursor"}})
	if caps[0].Setup == nil || caps[0].Setup.AuthenticationState != "unknown" || caps[1].Setup != nil {
		t.Fatalf("capabilities=%+v", caps)
	}
	selection, err := r.Resolver(provider.Codex)()
	if err != nil || selection.Binary != "" {
		t.Fatalf("untouched provider should preserve discovery: %v %v", selection, err)
	}
}
