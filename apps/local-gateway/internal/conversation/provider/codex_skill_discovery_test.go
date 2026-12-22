package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Optional real-binary contract check. No thread/start or turn/start, no model call.
func TestCodexSelectedExtraRootDiscovery(t *testing.T) {
	binary := os.Getenv("CODEX_SKILL_DISCOVERY_TEST_BINARY")
	if binary == "" {
		t.Skip("set CODEX_SKILL_DISCOVERY_TEST_BINARY for local Codex discovery check")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	skill := filepath.Join(root, "cache", "selected")
	unselected := filepath.Join(root, "cache", "unselected")
	workspace := filepath.Join(root, "workspace")
	for _, p := range []string{home, skill, unselected, workspace} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: isolated-demo\ndescription: Test fixture only\n---\nNo actions required."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unselected, "SKILL.md"), []byte("---\nname: unselected-demo\ndescription: Must not load\n---\nNot selected."), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "app-server", "--listen", "stdio://")
	cmd.Dir = workspace
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "CODEX_HOME=") && !strings.HasPrefix(v, "CODEX_SQLITE_HOME=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "CODEX_HOME="+home)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }()
	encoder := json.NewEncoder(in)
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	rpc := func(id int, method string, params any) map[string]any {
		t.Helper()
		if err := encoder.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		for scanner.Scan() {
			var m map[string]any
			if json.Unmarshal(scanner.Bytes(), &m) != nil {
				continue
			}
			if m["id"] == float64(id) {
				if m["error"] != nil {
					t.Fatalf("%s failed: %v", method, m["error"])
				}
				return m
			}
		}
		t.Fatalf("%s received no response: %v", method, scanner.Err())
		return nil
	}
	rpc(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "gateway-skill-contract", "version": "1"}, "capabilities": map[string]any{"experimentalApi": true}})
	encoder.Encode(map[string]any{"method": "initialized", "params": map[string]any{}})
	rpc(2, "skills/list", map[string]any{"cwds": []string{workspace}})
	rpc(3, "skills/extraRoots/set", map[string]any{"extraRoots": []string{skill}})
	result := rpc(4, "skills/list", map[string]any{"cwds": []string{workspace}})
	raw, _ := json.Marshal(result)
	if !strings.Contains(string(raw), "isolated-demo") || !strings.Contains(string(raw), "SKILL.md") || strings.Contains(string(raw), "unselected-demo") {
		t.Fatalf("selected cache root not discovered: %s", raw)
	}
	rpc(5, "skills/extraRoots/set", map[string]any{"extraRoots": []string{}})
	cleared, _ := json.Marshal(rpc(6, "skills/list", map[string]any{"cwds": []string{workspace}}))
	if strings.Contains(string(cleared), "isolated-demo") {
		t.Fatalf("extra roots persisted: %s", cleared)
	}
}
