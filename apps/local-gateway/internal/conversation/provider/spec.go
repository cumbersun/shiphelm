/**
 * @file apps/local-gateway/internal/conversation/provider/spec.go
 * @module local-conversation/provider
 * @description 冻结本地 CLI Provider 名称、探测命令与安全 argv 构造，供能力探测和 Adapter 共用。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"context"
	"fmt"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Name is a provider identifier carried by the frozen conversation protocol.
type Name string

const (
	Codex  Name = "codex"
	Cursor Name = "cursor"
	Claude Name = "claude"
)

// CommandSpec defines the executable and read-only probes for a provider.
type CommandSpec struct {
	Binary string
	Probes [][]string
}

// RunInput contains only values needed to construct a provider invocation.
type RunInput struct {
	Workflow         *protocol.WorkflowMCPConfig // Run-scoped artifact MCP, fetched over authenticated HTTP.
	RunID            string                      // Platform identity for diagnostic correlation only.
	Nexus            *protocol.NexusMCPConfig    // Trusted device-scoped snapshot, never provided by the browser.
	ManualMCPServers []any                       // Local Cursor ACP snapshot, never browser supplied.
	ManualMCPNames   []string                    // Local-only names eligible for per-operation approval.
	ManualMCPPath    string                      // Private MCP-only snapshot; never sent to the platform.
	NexusConfigPath  string                      // Private per-process Claude configuration.
	PermissionMode   string
	RequestApproval  func(context.Context, string, map[string]any) (bool, error)
	Skills           []SkillInput
	Provider         Name
	Workspace        string
	Model            string
	SessionID        string
	Prompt           string
	ImagePaths       []string
	ConversationID   string
	CodexHome        string // Internal trusted runtime path, never supplied by a browser.

	RequestInteraction func(context.Context, string, map[string]any) (InteractionResponse, error)
}

type SkillInput struct{ Name, Path string }

// Invocation is passed directly to exec.CommandContext; it is never shell-expanded.
type Invocation struct {
	Binary       string
	Args         []string
	PromptInArgv bool
}

// Spec returns the frozen Phase-0 probe contract.
func Spec(name Name) (CommandSpec, error) {
	switch name {
	case Codex:
		return CommandSpec{Binary: "codex", Probes: [][]string{{"--version"}, {"debug", "models", "--bundled"}}}, nil
	case Cursor:
		return CommandSpec{Binary: "cursor-agent", Probes: [][]string{{"--version"}, {"--list-models"}}}, nil
	case Claude:
		return CommandSpec{Binary: "claude", Probes: [][]string{{"--version"}}}, nil
	default:
		return CommandSpec{}, fmt.Errorf("unsupported provider %q", name)
	}
}

// ProductionExecutionReady enables implemented adapters. Readiness probes are
// diagnostic; CLI startup/authentication errors are returned by execution.
func ProductionExecutionReady(name Name) bool {
	return name == Codex || name == Cursor || name == Claude
}

// BuildInvocation builds argv without embedding the prompt or using a shell.
func BuildInvocation(input RunInput) (Invocation, error) {
	spec, err := Spec(input.Provider)
	if err != nil {
		return Invocation{}, err
	}

	if input.Nexus != nil {
		if err := input.Nexus.Validate(); err != nil {
			return Invocation{}, err
		}
	}
	if input.Workflow != nil {
		if err := input.Workflow.Validate(); err != nil {
			return Invocation{}, err
		}
	}
	var args []string
	switch input.Provider {
	case Codex:
		args = []string{"app-server", "--listen", "stdio://"}
		if input.Nexus != nil {
			config, _ := codexNexusConfig(input.Nexus)
			args = append(args, "-c", config)
		}
		if input.Workflow != nil {
			config, _ := codexWorkflowConfig(input.Workflow)
			args = append(args, "-c", config)
		}
	case Cursor:
		mode, err := protocol.NormalizePermissionMode(input.PermissionMode)
		if err != nil {
			return Invocation{}, err
		}
		switch mode {
		case "auto":
			args = []string{"--auto-review"}
		case "full":
			args = []string{"--force", "--sandbox", "disabled"}
		}
		args = append(args, "acp")
	case Claude:
		if input.PermissionMode != "" && input.PermissionMode != "ask" {
			return Invocation{}, fmt.Errorf("Claude Code 目前仅支持请求批准")
		}
		// Ignore local automatic allow rules and hooks. Managed policy still applies.
		args = []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose", "--permission-mode", "manual", "--permission-prompt-tool", "stdio", "--include-partial-messages", "--setting-sources", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--settings", `{"disableAllHooks":true}`, "--tools", "Bash,Read,Write,Edit,Glob,Grep"}
		if input.ManualMCPPath != "" {
			for i, arg := range args {
				if arg == "--mcp-config" {
					args[i+1] = input.ManualMCPPath
				}
			}
		}
		if input.Nexus != nil {
			if input.NexusConfigPath == "" {
				return Invocation{}, fmt.Errorf("Nexus 私有配置文件缺失")
			}
			for i, arg := range args {
				if arg == "--mcp-config" {
					args[i+1] = input.NexusConfigPath
				}
			}
		}
		if input.Model != "" {
			args = append(args, "--model", input.Model)
		}
		if input.SessionID != "" {
			args = append(args, "--resume", input.SessionID)
		}
	}

	return Invocation{Binary: spec.Binary, Args: args}, nil
}
