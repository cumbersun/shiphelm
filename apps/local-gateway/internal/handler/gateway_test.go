package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/local-gateway/pkg/types"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/platform"
)

type fakeManager struct {
	healthChecked bool
}

func (f *fakeManager) Install(context.Context, *platform.ComponentInfo) error    { return nil }
func (f *fakeManager) Uninstall(context.Context, *platform.ComponentInfo) error  { return nil }
func (f *fakeManager) IsInstalled(context.Context, *platform.ComponentInfo) bool { return false }
func (f *fakeManager) HealthCheck(context.Context) bool {
	f.healthChecked = true
	return true
}
func (f *fakeManager) ListInstalled(context.Context) []*platform.ComponentInfo { return nil }

func TestHealthCheckForStatusUsesNoLaunchOnlyForCodexGUI(t *testing.T) {
	mgr := &fakeManager{}
	if !healthCheckForStatus("cursor", mgr, context.Background()) {
		t.Fatal("expected cursor health check to return true")
	}
	if !mgr.healthChecked {
		t.Fatal("expected regular health check for non-codex GUI")
	}
}

func TestStatusDetectsCursorCLIIndependentlyOfGUI(t *testing.T) {
	for _, installed := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "installed"}[installed], func(t *testing.T) {
			dir := t.TempDir()
			binary := filepath.Join(dir, "cursor-agent")
			marker := filepath.Join(dir, "unexpected-launch")
			if installed {
				if err := os.WriteFile(binary, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("CODRIVER_CURSOR_PATH", binary)
			registry := platform.NewPlatformRegistry()
			registry.Register("cursor", &platform.Platform{Managers: map[string]platform.ComponentManager{"agent-gui": &fakeManager{}}})
			response := httptest.NewRecorder()
			(&GatewayHandler{Registry: registry}).HandleStatus(response, httptest.NewRequest("GET", "/api/gateway/status", nil))
			var payload struct {
				Data types.StatusData `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			foundCLI, foundGUI := false, false
			for _, item := range payload.Data.Platforms {
				if item.Name == "cursor-cli" && item.Mode == "cli" {
					foundCLI = true
					want := "not_installed"
					if installed {
						want = "installed"
					}
					if item.Status != want {
						t.Fatalf("CLI status = %s, want %s", item.Status, want)
					}
				}
				if item.Name == "cursor" && item.Mode == "gui" && item.Status == "installed" {
					foundGUI = true
				}
			}
			if !foundCLI || !foundGUI {
				t.Fatalf("independent CLI and GUI status missing: %+v", payload.Data.Platforms)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("status detection must not launch CLI")
			}
		})
	}
}
