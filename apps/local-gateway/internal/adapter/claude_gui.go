package adapter

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ClaudeGUIAdapter Claude Desktop (GUI) 适配器，通过 deeplink 唤起
// 使用 claude://code/new 进入 Claude Code 模式（加载 MCP），而非普通聊天模式
type ClaudeGUIAdapter struct{}

func (a *ClaudeGUIAdapter) Launch(_ context.Context, _ string, prompt string, folder string) error {
	needWarmup := !isProcessRunning("Claude")

	// Claude 未在线时，唤醒并等待就绪（内置一次兜底重试）
	if needWarmup {
		if err := wakeAndWait("Claude", "claude://"); err != nil {
			return err
		}
		// 进程就绪后，UI 仍需额外时间初始化。等待后再发送带 prompt 的 deeplink，
		// 避免 deeplink 在 UI 未就绪时被丢弃导致 prompt 空白。
		time.Sleep(3 * time.Second)
	}

	params := url.Values{}
	params.Set("q", prompt)
	if folder != "" {
		params.Set("folder", folder)
	}

	// 使用 claude://code/new 进入 Claude Code 模式，该模式会加载 MCP 服务器
	deeplink := fmt.Sprintf(
		"claude://code/new?%s",
		params.Encode(),
	)

	return openURL(deeplink)
}

func (a *ClaudeGUIAdapter) Focus(_ context.Context, _ string) error {
	if !isProcessRunning("Claude") {
		return fmt.Errorf("Claude GUI 会话已不可用")
	}
	return openURL("claude://")
}

// IsInstalled 检测 Claude Desktop 桌面应用是否已安装
func (a *ClaudeGUIAdapter) IsInstalled(_ context.Context) bool {
	return isAppInstalled("claude", "claude://")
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
