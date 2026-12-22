package executor

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/logger"
)

// guiInfo holds process name and app name for a platform.
type guiInfo struct {
	processName string // process pattern for ps/pkill
	appName     string // app name for `open -a`
}

// platformGUIInfo maps platform names to GUI process/app info.
var platformGUIInfo = map[string]guiInfo{
	"cursor": {processName: "Cursor", appName: "Cursor"},
	"claude": {processName: "Claude", appName: "Claude"},
	"codex":  {processName: "Codex", appName: "Codex"},
}

// killGUIProcess kills the GUI app process if running, so the next deeplink
// starts a fresh instance with the updated MCP configuration.
func killGUIProcess(ctx context.Context, platformName string) error {
	// 去除 -gui / -cli 后缀，映射到进程名
	baseName := stripModeSuffix(platformName)
	info, ok := platformGUIInfo[baseName]
	if !ok {
		return fmt.Errorf("未知的 GUI 平台: %s", platformName)
	}

	if !isProcessRunning(info.processName) {
		logger.Info(ctx, "[gui] %s 未运行，无需关闭", info.appName)
		return nil
	}

	logger.Info(ctx, "[gui] 关闭 %s 以应用新的 MCP 配置", info.appName)
	if err := killProcess(info.processName); err != nil {
		logger.Warn(ctx, "[gui] 终止 %s 失败: %v", info.appName, err)
	}

	// 各平台需要额外清理的关联进程
	var extraProcesses []string
	switch baseName {
	case "claude":
		// Claude Desktop 有 ShipIt 自动重启 bug，需要清理关联进程并等待更久
		extraProcesses = []string{"Claude ShipIt", "Claude-3p", "claude"}
	case "cursor":
		extraProcesses = []string{"Cursor ShipIt"}
	case "codex":
		extraProcesses = []string{"Codex ShipIt"}
	}
	for _, proc := range extraProcesses {
		_ = killProcess(proc)
	}

	killWait := 1 * time.Second
	if baseName == "claude" {
		killWait = 3 * time.Second
	}
	if baseName == "codex" {
		killWait = 2 * time.Second
	}
	time.Sleep(killWait)

	return nil
}

// stripModeSuffix removes -gui / -cli suffix from platform names.
// "claude-gui" → "claude", "cursor" → "cursor"
func stripModeSuffix(platformName string) string {
	if idx := len(platformName) - 4; idx > 0 {
		suffix := platformName[idx:]
		if suffix == "-gui" || suffix == "-cli" {
			return platformName[:idx]
		}
	}
	return platformName
}

// isProcessRunning checks if a process matching the pattern is running.
func isProcessRunning(pattern string) bool {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.Command("pgrep", "-f", pattern)
		return cmd.Run() == nil
	case "linux":
		cmd := exec.Command("pgrep", "-f", pattern)
		return cmd.Run() == nil
	case "windows":
		cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq "+pattern+".exe")
		out, err := cmd.Output()
		return err == nil && strings.Contains(string(out), pattern)
	default:
		return false
	}
}

// killProcess kills processes matching the pattern.
// On macOS, it first tries a graceful quit via osascript (equivalent to
// menu-bar Quit), which avoids crash-recovery dialogs on next launch.
// Falls back to pkill if the graceful quit fails or is not applicable.
func killProcess(pattern string) error {
	switch runtime.GOOS {
	case "darwin":
		// Try graceful quit via AppleScript first.
		// This is equivalent to clicking Quit in the menu bar and allows
		// the app to save state cleanly, avoiding crash-recovery prompts.
		quitErr := exec.Command("osascript", "-e",
			fmt.Sprintf(`tell application "%s" to quit`, pattern)).Run()
		if quitErr == nil {
			// Give the app a moment to exit cleanly after osascript.
			time.Sleep(500 * time.Millisecond)
			return nil
		}
		// Fall back to pkill if osascript failed (e.g., app not in
		// /Applications or not AppleScript-scriptable).
		return exec.Command("pkill", "-f", pattern).Run()
	case "linux":
		return exec.Command("pkill", "-f", pattern).Run()
	case "windows":
		return exec.Command("taskkill", "/F", "/IM", pattern+".exe").Run()
	default:
		return fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
	}
}
