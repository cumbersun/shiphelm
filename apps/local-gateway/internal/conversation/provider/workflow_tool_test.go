package provider

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWorkflowMCPInjectionPreservesOtherServers(t *testing.T) {
	cfg := &protocol.WorkflowMCPConfig{URL: "http://backend.example/mcp", Headers: map[string]string{"Authorization": "Bearer PRIVATE"}}
	inv, err := BuildInvocation(RunInput{Provider: Codex, Workflow: cfg})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(inv.Args, " ")
	if !strings.Contains(args, "mcp_servers.workflow") || strings.Contains(args, "PRIVATE") {
		t.Fatal(args)
	}
	_, env := codexWorkflowConfig(cfg)
	if len(env) != 1 || !strings.Contains(env[0], "PRIVATE") {
		t.Fatal(env)
	}
	original, err := claudeNexusFile(fixtureNexus())
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(original)
	merged, err := claudeWorkflowFile(original, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(merged)
	raw, _ := os.ReadFile(merged)
	var body struct {
		Servers map[string]any `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &body) != nil || len(body.Servers) != 2 || body.Servers["workflow"] == nil || body.Servers["nexus"] == nil {
		t.Fatal(string(raw))
	}
	info, _ := os.Stat(merged)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
}

func TestCodexWorkflowReachesStartAndResumeChild(t *testing.T) {
	a := newCodexAdapter(func(in RunInput) (Invocation, []string, error) {
		inv, err := BuildInvocation(in)
		inv.Args = append([]string{"-test.run=TestCodexAppServerHelperProcess", "--"}, inv.Args...)
		inv.Binary = os.Args[0]
		return inv, []string{"GO_CODEX_APP_SERVER_HELPER=1", "GO_CODEX_APP_SERVER_SCENARIO=workflow"}, err
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, session := range []string{"", "thread-main"} {
		in := RunInput{Provider: Codex, Workflow: fixtureWorkflow(), Workspace: t.TempDir(), Prompt: "fixture"}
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

func TestCursorWorkflowStartAndResume(t *testing.T) {
	for _, session := range []string{"", "session-1"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a := cursorTestAdapter("workflow")
		in := RunInput{Workspace: t.TempDir(), Prompt: "test", Workflow: fixtureWorkflow()}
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

func TestClaudeWorkflowPrivateConfigAndApproval(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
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
			if json.Unmarshal(data, &config) != nil || len(config.Servers) != 1 || config.Servers["workflow"]["type"] != "http" {
				t.Error("wrong MCP config")
			}
			inv, err := BuildInvocation(in)
			if err != nil {
				return inv, nil, err
			}
			if strings.Contains(strings.Join(inv.Args, " "), "Bearer fixture") || !strings.Contains(strings.Join(inv.Args, " "), configPath) {
				t.Error("unsafe invocation")
			}
			return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestClaudeStreamHelper$"}}, []string{"CLAUDE_STREAM_TEST=1", "CLAUDE_STREAM_SCENARIO=workflow"}, nil
		})
		calls := 0
		h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "test", Workflow: fixtureWorkflow(), RequestApproval: func(_ context.Context, _ string, details map[string]any) (bool, error) {
			calls++
			if details["action"] != "mcp__workflow__platform.register_artifact" {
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

func fixtureWorkflow() *protocol.WorkflowMCPConfig {
	return &protocol.WorkflowMCPConfig{URL: "http://backend.example/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}}
}
