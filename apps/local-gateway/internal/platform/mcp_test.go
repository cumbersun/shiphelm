package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCursorMCPRejectsInvalidConfigWithoutChangingFile(t *testing.T) {
	for _, server := range []MCPServerConfig{
		{Name: "nexus"},
		{Name: "nexus", Command: "  "},
		{Name: "nexus", URL: "  "},
		{Name: "nexus", URL: "not-a-url"},
		{Name: "nexus", URL: "file:///tmp/mcp"},
	} {
		path := filepath.Join(t.TempDir(), "mcp.json")
		original := []byte(`{"mcpServers":{"nexus":{"url":"https://manual.example/mcp","headers":{"Authorization":"Bearer fixture"}},"other":{"command":"keep"}},"setting":true}`)
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
		// The valid entry first also verifies that a bad batch cannot partially update the file.
		servers := []MCPServerConfig{{Name: "other", Command: "changed"}, server}
		err := (&CursorMCPInstaller{}).InstallToPaths(context.Background(), servers, []string{path})
		if err == nil {
			t.Errorf("invalid MCP config accepted: %+v", server)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, original) {
			t.Errorf("existing configuration changed after invalid input: %+v", server)
		}
	}
}

func TestCursorMCPValidConfigPreservesOtherServers(t *testing.T) {
	for _, server := range []MCPServerConfig{
		{Name: "nexus", URL: "https://resolved.example/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}},
		{Name: "nexus", Command: "npx", Args: []string{"fixture"}, Env: map[string]string{"FIXTURE": "value"}},
	} {
		path := filepath.Join(t.TempDir(), "mcp.json")
		if err := os.WriteFile(path, []byte(`{"mcpServers":{"nexus":{"command":"old"},"other":{"command":"keep"}},"setting":true}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := (&CursorMCPInstaller{}).InstallToPaths(context.Background(), []MCPServerConfig{server}, []string{path}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var root map[string]any
		if err := json.Unmarshal(data, &root); err != nil {
			t.Fatal(err)
		}
		servers := root["mcpServers"].(map[string]any)
		if servers["other"].(map[string]any)["command"] != "keep" || root["setting"] != true {
			t.Fatal("unrelated configuration changed")
		}
		got := servers["nexus"].(map[string]any)
		if server.URL != "" {
			if got["url"] != server.URL || got["headers"].(map[string]any)["Authorization"] != "Bearer fixture" {
				t.Fatal("HTTP configuration lost")
			}
		} else if got["command"] != server.Command || got["args"].([]any)[0] != "fixture" || got["env"].(map[string]any)["FIXTURE"] != "value" {
			t.Fatal("stdio configuration lost")
		}
	}
}
