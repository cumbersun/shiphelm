package platform

import (
	"net/http"
	"os"
	"time"

	"gateai_aicp/apps/local-gateway/internal/adapter"
	"gateai_aicp/apps/local-gateway/internal/config"
)

// RegisterPlatforms 注册所有平台
func RegisterPlatforms(mcpCfg config.MCPConfig, workingDir string) {
	// Create a shared HTTP client for skill downloads
	httpClient := &http.Client{
		Timeout: 5 * time.Minute,
	}

	Registry.Register("cursor", NewCursorPlatform(mcpCfg, httpClient))
	Registry.Register("claude", NewClaudePlatform(mcpCfg, workingDir, httpClient))
	Registry.Register("codex", NewCodexPlatform(mcpCfg, workingDir, httpClient))
}

// ---- Cursor Platform ----

func NewCursorPlatform(mcpCfg config.MCPConfig, httpClient *http.Client) *Platform {
	homeDir, _ := os.UserHomeDir()
	return &Platform{
		Name:    "cursor",
		BaseDir: homeDir + "/.cursor",
		Modes:   []Mode{ModeGUI},
		Managers: map[string]ComponentManager{
			"skill":     NewSkillManager(homeDir+"/.cursor/skills", httpClient),
			"mcp":       NewMCPManager(&CursorMCPInstaller{}),
			"plugin":    NewPluginInstaller(httpClient, "cursor", "", ""),
			"agent":     NewAgentChecker("cursor"),
			"agent-gui": NewGUIChecker("cursor"),
		},
		Launchers: map[Mode]adapter.Adapter{
			ModeGUI: &adapter.CursorAdapter{},
		},
	}
}

// ---- Claude Platform ----

func NewClaudePlatform(mcpCfg config.MCPConfig, workingDir string, httpClient *http.Client) *Platform {
	homeDir, _ := os.UserHomeDir()
	return &Platform{
		Name:    "claude",
		BaseDir: homeDir + "/.claude",
		Modes:   []Mode{ModeCLI, ModeGUI},
		Managers: map[string]ComponentManager{
			"skill":     NewSkillManager(homeDir+"/.claude/skills", httpClient),
			"mcp":       NewMCPManager(&ClaudeMCPInstaller{}),
			"plugin":    NewPluginInstaller(httpClient, "claude", "", "aimarkt-marketplace"),
			"agent":     NewAgentChecker("claude"),
			"agent-cli": NewCLIChecker("claude"),
			"agent-gui": NewGUIChecker("claude"),
		},
		Launchers: map[Mode]adapter.Adapter{
			ModeCLI: &adapter.ClaudeAdapter{WorkingDir: workingDir},
			ModeGUI: &adapter.ClaudeGUIAdapter{},
		},
	}
}

// ---- Codex Platform ----

func NewCodexPlatform(mcpCfg config.MCPConfig, workingDir string, httpClient *http.Client) *Platform {
	homeDir, _ := os.UserHomeDir()
	return &Platform{
		Name:    "codex",
		BaseDir: homeDir + "/.codex",
		Modes:   []Mode{ModeCLI, ModeGUI},
		Managers: map[string]ComponentManager{
			"skill":     NewSkillManager(homeDir+"/.codex/skills", httpClient),
			"mcp":       NewMCPManager(&CodexMCPInstaller{}),
			"plugin":    NewPluginInstaller(httpClient, "codex", "", ""),
			"agent":     NewAgentChecker("codex"),
			"agent-cli": NewCLIChecker("codex"),
			"agent-gui": NewGUIChecker("codex"),
		},
		Launchers: map[Mode]adapter.Adapter{
			ModeCLI: &adapter.CodexAdapter{WorkingDir: workingDir},
			ModeGUI: &adapter.CodexGUIAdapter{WorkingDir: workingDir},
		},
	}
}
