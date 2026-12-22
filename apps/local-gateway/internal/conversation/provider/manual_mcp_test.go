package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManualCodexMCPPreserved(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "personal")
	os.Mkdir(source, 0700)
	os.WriteFile(filepath.Join(source, "config.toml"), []byte("[mcp_servers.manual]\nurl='https://fixture.example/mcp'\n"), 0600)
	home, err := prepareScopedCodexHome(filepath.Join(root, "scoped"), source, "b", "u", "g")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	if !strings.Contains(string(b), "mcp_servers.manual") {
		t.Fatal("personal MCP was removed")
	}
}

func TestManualCursorMCPRefresh(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, ".cursor")
	os.Mkdir(source, 0700)
	t.Setenv("CURSOR_CONFIG_DIR", source)
	original := `{"mcpServers":{"manual":{"url":"https://fixture.example/mcp","headers":{"Authorization":"fixture"}}},"unrelated":"omit"}`
	os.WriteFile(filepath.Join(source, "mcp.json"), []byte(original), 0600)
	a, err := NewScopedCursorAdapter(home, "b", "u", "g")
	if err != nil {
		t.Fatal(err)
	}
	factory := a.(*scopedCursorAdapter).factory
	_, env, err := factory(RunInput{Provider: Cursor, ConversationID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	var dest string
	for _, e := range env {
		if strings.HasPrefix(e, "CURSOR_CONFIG_DIR=") {
			dest = filepath.Join(strings.TrimPrefix(e, "CURSOR_CONFIG_DIR="), "mcp.json")
		}
	}
	b, _ := os.ReadFile(dest)
	var config map[string]any
	json.Unmarshal(b, &config)
	servers, _ := config["mcpServers"].(map[string]any)
	if servers["manual"] == nil {
		t.Fatal("personal MCP not copied")
	}
	if config["unrelated"] != nil {
		t.Fatal("unrelated settings copied")
	}
	info, _ := os.Stat(dest)
	if info.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
	os.Remove(filepath.Join(source, "mcp.json"))
	if _, _, err = factory(RunInput{Provider: Cursor, ConversationID: "c"}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(dest)
	if strings.Contains(string(b), "fixture") {
		t.Fatal("stale MCP retained")
	}
}

func TestManualClaudeMCPApprovalAndCleanup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	original := `{"mcpServers":{"nexus":{"type":"http","url":"https://fixture.example/mcp","headers":{"Authorization":"fixture"}}},"permissions":{"allow":["*"]},"hooks":{}}`
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(original), 0600)
	for _, allow := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var configPath string
		a := newClaudeAdapter(func(in RunInput) (Invocation, []string, error) {
			inv, err := BuildInvocation(in)
			if err != nil {
				return inv, nil, err
			}
			for i, arg := range inv.Args {
				if arg == "--mcp-config" {
					configPath = inv.Args[i+1]
				}
			}
			b, err := os.ReadFile(configPath)
			if err != nil {
				return Invocation{}, nil, err
			}
			if strings.Contains(string(b), "permissions") || !strings.Contains(string(b), "fixture.example") {
				t.Error("wrong MCP-only snapshot")
			}
			if strings.Contains(strings.Join(inv.Args, " "), "fixture") {
				t.Error("credentials in argv")
			}
			return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestClaudeStreamHelper$"}}, []string{"CLAUDE_STREAM_TEST=1", "CLAUDE_STREAM_SCENARIO=nexus"}, nil
		})
		calls := 0
		h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "test", RequestApproval: func(context.Context, string, map[string]any) (bool, error) { calls++; return allow, nil }}, &collectingSink{})
		if err != nil {
			t.Fatal(err)
		}
		r := <-h.Done
		want := "deny"
		if allow {
			want = "allow"
		}
		if r.Err != nil || r.FinalText != want || calls != 1 {
			t.Fatal("MCP approval failed", r.Err, r.FinalText, calls)
		}
		if _, err := os.Stat(configPath); !os.IsNotExist(err) {
			t.Fatal("snapshot not removed")
		}
	}
	b, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	if string(b) != original {
		t.Fatal("personal config modified")
	}
}

func TestManualClaudeLocalScopeAndDisabled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	workspace := t.TempDir()
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"shared": map[string]any{"command": "global"}, "disabled": map[string]any{"command": "no"}}, "projects": map[string]any{workspace: map[string]any{"mcpServers": map[string]any{"shared": map[string]any{"command": "local"}, "custom": map[string]any{"command": "custom"}}, "disabledMcpServers": []string{"disabled"}}}})
	os.WriteFile(filepath.Join(dir, ".claude.json"), data, 0600)
	path, names, err := claudeManualMCPFile(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "local") || strings.Contains(string(b), "global") || strings.Contains(string(b), "disabled") {
		t.Fatal("wrong scope selection")
	}
	if !manualMCPTool("mcp__custom__search", names) || manualMCPTool("mcp__unknown__search", names) || manualMCPTool("mcp__custom__", names) {
		t.Fatal("wrong approval boundary")
	}
}

func TestManualMCPMissingAndMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	if servers, err := readManualMCP(path); err != nil || len(servers) != 0 {
		t.Fatal("missing config must be empty")
	}
	for _, data := range []string{`{"mcpServers":`, `{"mcpServers":{"bad":null}}`, `{"mcpServers":{"bad":"secret-fixture"}}`} {
		os.WriteFile(path, []byte(data), 0600)
		if _, err := readManualMCP(path); err == nil || strings.Contains(err.Error(), "secret-fixture") {
			t.Fatal("malformed config must fail without exposing contents")
		}
	}
}

func TestManualCursorACPStartAndResume(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"mcpServers":{"nexus":{"url":"https://nexus.example/mcp","headers":{"Authorization":"${env:MCP_FIXTURE_TOKEN}"}}}}`), 0600)
	t.Setenv("MCP_FIXTURE_TOKEN", "Bearer fixture")
	for _, session := range []string{"", "session-1"} {
		a := cursorTestAdapter("nexus")
		factory := a.factory
		a.factory = func(in RunInput) (Invocation, []string, error) {
			inv, env, err := factory(in)
			return inv, append(env, "CURSOR_CONFIG_DIR="+dir), err
		}
		a.manualMCP = true
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		in := RunInput{Workspace: t.TempDir(), Prompt: "test"}
		var h ProcessHandle
		var err error
		if session == "" {
			h, err = a.Start(ctx, in, &collectingSink{})
		} else {
			h, err = a.Resume(ctx, in, session, &collectingSink{})
		}
		if err != nil {
			t.Fatal(err)
		}
		if r := <-h.Done; r.Err != nil {
			t.Fatal(r.Err)
		}
	}
}

func TestManualCursorStdioDisabledAndEnvironment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	t.Setenv("MCP_FIXTURE_TOKEN", "fixture")
	os.WriteFile(path, []byte(`{"mcpServers":{"off":{"disabled":true,"url":"https://disabled.example"},"local":{"command":"node","args":["${workspaceFolder}/server.js"],"env":{"TOKEN":"${env:MCP_FIXTURE_TOKEN}"}}}}`), 0600)
	servers, err := cursorManualMCPServers(path, dir)
	if err != nil || len(servers) != 1 {
		t.Fatal(err, len(servers))
	}
	server := servers[0].(map[string]any)
	if server["command"] != "node" || server["args"].([]string)[0] != filepath.Join(dir, "server.js") {
		t.Fatal("stdio conversion failed")
	}
	if _, err := expandCursorMCPValue("${env:CODRIVER_NONEXISTENT_MCP_FIXTURE}", dir); err == nil {
		t.Fatal("missing env silently accepted")
	}
}
