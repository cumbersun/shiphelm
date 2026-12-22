package provider

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallationCheckNeverAuthenticatesOrQueriesModels(t *testing.T) {
	for _, name := range []Name{Codex, Cursor, Claude} {
		t.Run(string(name), func(t *testing.T) {
			dir := t.TempDir()
			binary := filepath.Join(dir, "cli")
			marker := filepath.Join(dir, "unexpected")
			script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo '0.0.1'; exit 0; fi\nif [ \"$1\" = \"--help\" ]; then echo '--auto-review --force --sandbox'; exit 0; fi\ntouch '" + marker + "'\nexit 1\n"
			if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv(providerPathEnvironment(name), binary)
			adapter, err := NewAdapter(name)
			if err != nil {
				t.Fatal(err)
			}
			capability, err := adapter.Probe(context.Background())
			if err != nil || !capability.Installed {
				t.Fatalf("installation should ignore version/login: %+v, %v", capability, err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("installation check launched auth/model command")
			}
		})
	}
}
