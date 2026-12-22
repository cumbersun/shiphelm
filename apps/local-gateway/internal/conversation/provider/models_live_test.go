package provider

import (
	"context"
	"os"
	"testing"
	"time"
)

// Explicit opt-in: catalog reads only, without prompts or interactive login.
func TestInstalledModelCatalogsLive(t *testing.T) {
	if os.Getenv("CODRIVER_MODELS_LIVE_TEST") != "1" {
		t.Skip("requires local CLI opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adapters := map[Name]ProviderAdapter{}
	for _, name := range []Name{Codex, Cursor, Claude} {
		adapter, err := NewAdapter(name)
		if err != nil {
			t.Fatal(err)
		}
		adapters[name] = adapter
	}
	for _, capability := range ProbeCapabilities(ctx, adapters) {
		t.Logf("provider=%s installed=%t available=%t models=%d", capability.Provider, capability.Installed, capability.Available, len(capability.Models))
		if capability.Installed && !capability.Available {
			t.Errorf("model lookup blocked sending for %s", capability.Provider)
		}
		for _, model := range capability.Models {
			t.Logf("  model=%s label=%s", model.ID, model.Label)
		}
	}
}
