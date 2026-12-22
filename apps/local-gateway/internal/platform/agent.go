package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// CLIChecker 检查 CLI 命令是否在 PATH 中
type CLIChecker struct {
	command string
}

func (c *CLIChecker) Install(ctx context.Context, info *ComponentInfo) error   { return nil }
func (c *CLIChecker) Uninstall(ctx context.Context, info *ComponentInfo) error { return nil }

func (c *CLIChecker) IsInstalled(ctx context.Context, info *ComponentInfo) bool {
	if c.command == "" {
		return false
	}
	_, err := exec.LookPath(c.command)
	return err == nil
}

func (c *CLIChecker) HealthCheck(ctx context.Context) bool {
	return c.IsInstalled(ctx, nil)
}

func (c *CLIChecker) ListInstalled(ctx context.Context) []*ComponentInfo {
	if c.HealthCheck(ctx) {
		return []*ComponentInfo{{Type: "agent", Key: c.command + "-cli"}}
	}
	return nil
}

// GUIChecker 检查桌面应用是否已安装
type GUIChecker struct {
	appName string
}

func (g *GUIChecker) Install(ctx context.Context, info *ComponentInfo) error   { return nil }
func (g *GUIChecker) Uninstall(ctx context.Context, info *ComponentInfo) error { return nil }

func (g *GUIChecker) IsInstalled(ctx context.Context, info *ComponentInfo) bool {
	return isAppInstalledWithOptions(g.appName, g.appName+"://", true)
}

func (g *GUIChecker) HealthCheck(ctx context.Context) bool {
	return g.IsInstalled(ctx, nil)
}

func (g *GUIChecker) HealthCheckNoLaunch(ctx context.Context) bool {
	return isAppInstalledWithOptions(g.appName, g.appName+"://", false)
}

func (g *GUIChecker) ListInstalled(ctx context.Context) []*ComponentInfo {
	if g.HealthCheck(ctx) {
		return []*ComponentInfo{{Type: "agent", Key: g.appName + "-gui"}}
	}
	return nil
}

// NewCLIChecker 创建 CLI 检测器
func NewCLIChecker(command string) *CLIChecker {
	return &CLIChecker{command: command}
}

// NewGUIChecker 创建 GUI 检测器
func NewGUIChecker(appName string) *GUIChecker {
	return &GUIChecker{appName: appName}
}

// AgentChecker 兼容壳，保留给只关心"平台是否可用"的场景
type AgentChecker struct {
	cliChecker *CLIChecker
	guiChecker *GUIChecker
}

func NewAgentChecker(platformName string) *AgentChecker {
	cmd := platformName
	switch platformName {
	case "cursor":
		cmd = ""
	case "claude":
		cmd = "claude"
	case "codex":
		cmd = "codex"
	}
	var cli *CLIChecker
	if cmd != "" {
		cli = NewCLIChecker(cmd)
	}
	return &AgentChecker{
		cliChecker: cli,
		guiChecker: NewGUIChecker(platformName),
	}
}

func (c *AgentChecker) Install(ctx context.Context, info *ComponentInfo) error   { return nil }
func (c *AgentChecker) Uninstall(ctx context.Context, info *ComponentInfo) error { return nil }

func (c *AgentChecker) IsInstalled(ctx context.Context, info *ComponentInfo) bool {
	if c.cliChecker != nil && c.cliChecker.IsInstalled(ctx, info) {
		return true
	}
	return c.guiChecker.IsInstalled(ctx, info)
}

func (c *AgentChecker) HealthCheck(ctx context.Context) bool {
	return c.IsInstalled(ctx, nil)
}

func (c *AgentChecker) ListInstalled(ctx context.Context) []*ComponentInfo {
	var result []*ComponentInfo
	if c.cliChecker != nil {
		result = append(result, c.cliChecker.ListInstalled(ctx)...)
	}
	result = append(result, c.guiChecker.ListInstalled(ctx)...)
	return result
}

// isAppInstalled 检测桌面应用是否已安装
// macOS: 检查 /Applications 或 ~/Applications 下是否存在对应的 .app
// Linux: 通过 xdg-settings 检查默认应用
func isAppInstalled(appName, urlScheme string) bool {
	return isAppInstalledWithOptions(appName, urlScheme, true)
}

func isAppInstalledWithOptions(appName, urlScheme string, allowDeeplinkFallback bool) bool {
	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		for _, app := range macOSAppNames(appName) {
			appPaths := []string{
				"/Applications/" + app + ".app",
				filepath.Join(home, "Applications", app+".app"),
			}
			for _, p := range appPaths {
				if _, err := os.Stat(p); err == nil {
					return true
				}
			}
		}
		if !allowDeeplinkFallback {
			return false
		}
		cmd := exec.Command("open", urlScheme)
		if err := cmd.Run(); err == nil {
			return true
		}
		return false
	case "linux":
		cmd := exec.Command("xdg-settings", "get", "default-url-scheme-handler", strings.TrimSuffix(urlScheme, "://"))
		out, err := cmd.Output()
		return err == nil && len(strings.TrimSpace(string(out))) > 0
	default:
		return false
	}
}

func macOSAppNames(appName string) []string {
	switch appName {
	case "codex":
		return []string{"Codex", "ChatGPT"}
	default:
		return []string{capitalize(appName)}
	}
}

func capitalize(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
