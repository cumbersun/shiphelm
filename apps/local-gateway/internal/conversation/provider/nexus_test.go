package provider

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func fixtureNexus() *protocol.NexusMCPConfig {
	return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}}
}

func TestCursorNexusStartAndResume(t *testing.T) {
	for _, session := range []string{"", "session-1"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a := cursorTestAdapter("nexus")
		in := RunInput{Workspace: t.TempDir(), Prompt: "test", Nexus: fixtureNexus()}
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
		if result := <-h.Done; result.Err != nil {
			t.Fatal(result.Err)
		}
	}
}

func TestClaudeNexusPrivateConfigAndApproval(t *testing.T) {
	for _, allow := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var configPath string
		a := newClaudeAdapter(func(in RunInput) (Invocation, []string, error) {
			configPath = in.NexusConfigPath
			data, err := os.ReadFile(configPath)
			if err != nil {
				return Invocation{}, nil, err
			}
			info, _ := os.Stat(configPath)
			if info.Mode().Perm() != 0600 {
				t.Error("unsafe config permissions")
			}
			var config struct {
				Servers map[string]map[string]any `json:"mcpServers"`
			}
			if json.Unmarshal(data, &config) != nil || len(config.Servers) != 1 || config.Servers["nexus"]["type"] != "http" {
				t.Error("wrong MCP config")
			}
			inv, err := BuildInvocation(in)
			if err != nil {
				return inv, nil, err
			}
			if strings.Contains(strings.Join(inv.Args, " "), "Bearer fixture") || !strings.Contains(strings.Join(inv.Args, " "), configPath) {
				t.Error("unsafe invocation")
			}
			return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestClaudeStreamHelper$"}}, []string{"CLAUDE_STREAM_TEST=1", "CLAUDE_STREAM_SCENARIO=nexus"}, nil
		})
		calls := 0
		h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "test", Nexus: fixtureNexus(), RequestApproval: func(_ context.Context, _ string, details map[string]any) (bool, error) {
			calls++
			if details["action"] != "mcp__nexus__search" {
				t.Error(details)
			}
			return allow, nil
		}}, &collectingSink{})
		if err != nil {
			t.Fatal(err)
		}
		result := <-h.Done
		want := "deny"
		if allow {
			want = "allow"
		}
		if result.Err != nil || result.FinalText != want || calls != 1 {
			t.Fatal(result.Err, result.FinalText, calls)
		}
		if _, err := os.Stat(configPath); !os.IsNotExist(err) {
			t.Fatal("temporary credentials not removed")
		}
	}
}

func TestCodexNexusUsesProcessEnvironmentNotSecretArgv(t *testing.T) {
	inv, err := BuildInvocation(RunInput{Provider: Codex, Nexus: fixtureNexus()})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(inv.Args, " ")
	if !strings.Contains(args, "mcp_servers") || !strings.Contains(args, "env_http_headers") || strings.Contains(args, "Bearer fixture") {
		t.Fatal("missing or unsafe Nexus override", args)
	}
}

func TestCodexNexusReachesStartAndResumeChild(t *testing.T) {
	a := newCodexAdapter(func(in RunInput) (Invocation, []string, error) {
		inv, err := BuildInvocation(in)
		inv.Args = append([]string{"-test.run=TestCodexAppServerHelperProcess", "--"}, inv.Args...)
		inv.Binary = os.Args[0]
		return inv, []string{"GO_CODEX_APP_SERVER_HELPER=1", "GO_CODEX_APP_SERVER_SCENARIO=nexus"}, err
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, session := range []string{"", "thread-main"} {
		in := RunInput{Provider: Codex, Nexus: fixtureNexus(), Workspace: t.TempDir(), Prompt: "fixture"}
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
		if result := <-h.Done; result.Err != nil {
			t.Fatal(result.Err)
		}
	}
}

func TestCursorRejectsMissingHTTPMCPCapability(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h, err := cursorTestAdapter("nexus-unsupported").Start(ctx, RunInput{Workspace: t.TempDir(), Nexus: fixtureNexus()}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	if result := <-h.Done; result.Err == nil || !strings.Contains(result.Err.Error(), "Nexus HTTP MCP") {
		t.Fatal(result.Err)
	}
}

func TestClaudeDoesNotApproveNexusWithoutInjectedConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls := 0
	h, err := claudeTestAdapter("nexus").Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "fixture", RequestApproval: func(context.Context, string, map[string]any) (bool, error) { calls++; return true, nil }}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-h.Done
	if result.Err != nil || result.FinalText != "deny" || calls != 0 {
		t.Fatal(result.Err, result.FinalText, calls)
	}
}
