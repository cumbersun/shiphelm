package provider

import (
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"path/filepath"
	"testing"
)

func TestCodexConfiguredDefaultModel(t *testing.T) {
	for _, tc := range []struct{ name, config, want string }{
		{"root", "model='chosen'", "chosen"},
		{"profile", "model='chosen'\nprofile='work'\n[profiles.work]\nmodel='custom'", "custom"},
		{"profile inherits", "model='chosen'\nprofile='work'\n[profiles.work]\nmodel_provider='custom'", "chosen"},
		{"not configured", "", "catalog"},
		{"invalid config", "model = [", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			models := codexConfiguredModels(home, []protocol.Model{{ID: "catalog", Label: "Catalog", IsDefault: true}, {ID: "chosen", Label: "Chosen"}})
			defaults := []string{}
			for _, m := range models {
				if m.IsDefault {
					defaults = append(defaults, m.ID)
				}
			}
			if tc.want == "" {
				if len(defaults) != 0 {
					t.Fatalf("unexpected defaults: %v", defaults)
				}
				return
			}
			if len(defaults) != 1 || defaults[0] != tc.want {
				t.Fatalf("defaults=%v want=%s", defaults, tc.want)
			}
		})
	}
}
