package config

import "testing"

func TestNexusMaterialUploadFollowsNexusEnabled(t *testing.T) {
	enabled := true
	disabled := false
	legacyOff := false
	legacyOn := true

	base := Config{Nexus: NexusConf{
		Enabled:               &enabled,
		BaseURL:               "https://nexus.example",
		APIKey:                "key",
		APIToken:              "token",
		MaterialUploadEnabled: &legacyOff,
	}}
	if !base.NexusMaterialUploadEnabled() {
		t.Fatal("enabled Nexus should enable direct material imports")
	}

	base.Nexus.Enabled = &disabled
	base.Nexus.MaterialUploadEnabled = &legacyOn
	if base.NexusMaterialUploadEnabled() {
		t.Fatal("disabled Nexus must disable direct material imports")
	}

	base.Nexus.Enabled = &enabled
	base.Nexus.APIToken = ""
	if base.NexusMaterialUploadEnabled() {
		t.Fatal("incomplete Nexus credentials must disable direct material imports")
	}
}
