package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/platform"
)

func TestExecutePreRejectsEmptyNexusFromBackend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	original := []byte(`{"mcpServers":{"nexus":{"url":"https://manual.example/mcp","headers":{"Authorization":"Bearer fixture"}},"other":{"command":"keep"}}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/internal/v1/tasks/fixture-task":
			data = map[string]any{"id": "fixture-task"}
		case "/internal/v1/tasks/fixture-task/components":
			data = map[string]any{
				"mcp_servers":        []any{map[string]any{"name": "nexus", "config": map[string]any{}}},
				"mcp_config_targets": []any{map[string]any{"type": "cursor", "paths": []string{path}}},
			}
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": data})
	}))
	defer server.Close()
	registry := platform.NewPlatformRegistry()
	registry.Register("cursor", &platform.Platform{Name: "cursor", Managers: map[string]platform.ComponentManager{
		"mcp": platform.NewMCPManager(&platform.CursorMCPInstaller{}),
	}})
	p := NewPipeline(registry, client.NewBackendClient(server.URL, time.Second))
	Tasks.Set("fixture-task", &TaskStatus{TaskID: "fixture-task"})
	got, err := p.executePre(context.Background(), LaunchConfig{TaskID: "fixture-task", PlatformName: "cursor", UserID: "fixture"})
	if err == nil || got != nil || !strings.Contains(err.Error(), "nexus") {
		t.Errorf("invalid MCP must stop preparation: result=%v error=%v", got, err)
	}
	status := Tasks.Get("fixture-task")
	if len(status.MCPInstalls) != 1 || status.MCPInstalls[0].Status != "failed" {
		t.Errorf("MCP failure not reported: %+v", status.MCPInstalls)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, original) {
		t.Fatal("task preparation overwrote the user's existing MCP configuration")
	}
}
