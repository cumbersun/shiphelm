/**
 * @file apps/local-gateway/internal/conversation/provider/spec_test.go
 * @module local-conversation/provider
 * @description 冻结三个本地 CLI Provider 的探测与启动参数契约。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCommandSpec(t *testing.T) {
	tests := []struct {
		name       string
		provider   Name
		wantBinary string
		wantProbe  [][]string
	}{
		{name: "codex", provider: Codex, wantBinary: "codex", wantProbe: [][]string{{"--version"}, {"debug", "models", "--bundled"}}},
		{name: "cursor", provider: Cursor, wantBinary: "cursor-agent", wantProbe: [][]string{{"--version"}, {"--list-models"}}},
		{name: "claude", provider: Claude, wantBinary: "claude", wantProbe: [][]string{{"--version"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := Spec(tt.provider)
			if err != nil {
				t.Fatal(err)
			}
			if spec.Binary != tt.wantBinary {
				t.Fatalf("binary = %q, want %q", spec.Binary, tt.wantBinary)
			}
			if !reflect.DeepEqual(spec.Probes, tt.wantProbe) {
				t.Fatalf("probes = %#v, want %#v", spec.Probes, tt.wantProbe)
			}
		})
	}
}

func TestBuildInvocationUsesArgvAndStdin(t *testing.T) {
	tests := []struct {
		name     string
		input    RunInput
		wantArgs []string
	}{
		{
			name:     "codex app server",
			input:    RunInput{Provider: Codex, Workspace: "/tmp/work space", Model: "gpt-test"},
			wantArgs: []string{"app-server", "--listen", "stdio://"},
		},
		{
			name:     "cursor resume",
			input:    RunInput{Provider: Cursor, Workspace: "/tmp/work space", Model: "cursor-model", SessionID: "cursor-session"},
			wantArgs: []string{"acp"},
		},
		{
			name:     "claude resume",
			input:    RunInput{Provider: Claude, Workspace: "/tmp/work space", Model: "claude-model", SessionID: "claude-session"},
			wantArgs: []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose", "--permission-mode", "manual", "--permission-prompt-tool", "stdio", "--include-partial-messages", "--setting-sources", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--settings", `{"disableAllHooks":true}`, "--tools", "Bash,Read,Write,Edit,Glob,Grep", "--model", "claude-model", "--resume", "claude-session"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildInvocation(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Args, tt.wantArgs) {
				t.Fatalf("args = %#v, want %#v", got.Args, tt.wantArgs)
			}
			if got.PromptInArgv {
				t.Fatal("prompt must be written through stdin, not argv")
			}
		})
	}
}

func TestClaudeInvocationPreservesHostApproval(t *testing.T) {
	inv, err := BuildInvocation(RunInput{Provider: Claude, PermissionMode: "ask", Prompt: "private prompt"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(inv.Args, " ")
	for _, required := range []string{"--permission-mode manual", "--permission-prompt-tool stdio", "--include-partial-messages"} {
		if !strings.Contains(joined, required) {
			t.Errorf("missing %s: %s", required, joined)
		}
	}
	if strings.Contains(joined, "bypassPermissions") || strings.Contains(joined, "private prompt") {
		t.Fatal(joined)
	}
	for _, mode := range []string{"auto", "full"} {
		if _, err := BuildInvocation(RunInput{Provider: Claude, PermissionMode: mode}); err == nil {
			t.Errorf("accepted %s", mode)
		}
	}
}

func TestUnsupportedProviderFailsClosed(t *testing.T) {
	if _, err := Spec(Name("other")); err == nil {
		t.Fatal("expected unsupported provider error")
	}
}

func TestProductionExecutionEnablesAllImplementedAdapters(t *testing.T) {
	for _, name := range []Name{Codex, Cursor, Claude} {
		if !ProductionExecutionReady(name) {
			t.Fatalf("%s must allow execution attempts", name)
		}
	}
	if ProductionExecutionReady(Name("unknown")) {
		t.Fatal("unknown provider enabled")
	}
}

func TestResolveProviderExecutablePrefersExplicitCodexPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codex-custom")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODRIVER_CODEX_PATH", path)
	got, err := resolveProviderExecutable(context.Background(), Codex)
	want, realErr := filepath.EvalSymlinks(path)
	if realErr != nil {
		t.Fatal(realErr)
	}
	if err != nil || got != want {
		t.Fatalf("path=%q err=%v", got, err)
	}
}

func TestCodexMinimumVersion(t *testing.T) {
	for _, tt := range []struct {
		version string
		want    bool
	}{
		{version: "codex-cli 0.121.9", want: false},
		{version: "codex-cli 0.122.0", want: true},
		{version: "codex-cli 0.144.6", want: true},
	} {
		if got := codexVersionAtLeast(tt.version, 0, 122, 0); got != tt.want {
			t.Fatalf("codexVersionAtLeast(%q)=%v, want %v", tt.version, got, tt.want)
		}
	}
}

func TestCodexDesktopInstallationCandidates(t *testing.T) {
	for _, root := range []string{"/Applications", filepath.Join(os.Getenv("HOME"), "Applications")} {
		for _, suffix := range []string{"ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex", "Codex.app/Contents/Resources/codex"} {
			want := filepath.Join(root, suffix)
			found := false
			for _, got := range commonProviderPaths(Codex) {
				if got == want {
					found = true
				}
			}
			if !found {
				t.Errorf("missing desktop CLI candidate %s", want)
			}
		}
	}
}

func TestCursorPermissionInvocation(t *testing.T) {
	for _, tc := range []struct {
		mode string
		args []string
	}{
		{"ask", []string{"acp"}},
		{"auto", []string{"--auto-review", "acp"}},
		{"full", []string{"--force", "--sandbox", "disabled", "acp"}},
	} {
		inv, err := BuildInvocation(RunInput{Provider: Cursor, PermissionMode: tc.mode})
		if err != nil || !reflect.DeepEqual(inv.Args, tc.args) {
			t.Fatalf("%s: %+v %v", tc.mode, inv, err)
		}
	}
	if _, err := BuildInvocation(RunInput{Provider: Cursor, PermissionMode: "invalid"}); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestCursorPermissionModesFromHelp(t *testing.T) {
	for _, tc := range []struct {
		help string
		want []string
	}{
		{"", []string{"ask"}},
		{"--auto-review", []string{"ask", "auto"}},
		{"--force --sandbox", []string{"ask", "full"}},
		{"--force --sandbox --auto-review", []string{"ask", "auto", "full"}},
	} {
		if got := cursorPermissionModes(tc.help); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %v", tc.help, got)
		}
	}
}
