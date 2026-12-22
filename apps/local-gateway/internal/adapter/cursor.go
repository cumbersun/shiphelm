package adapter

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// CursorAdapter Cursor 平台适配器，通过自定义协议 deeplink 唤起
type CursorAdapter struct{}

func (a *CursorAdapter) Launch(_ context.Context, _ string, prompt string, folder string) error {
	// 使用 Cursor 自定义协议拉起并输入提示词
	deeplink := fmt.Sprintf(
		"cursor://gateai.cursor-workspace-prompt/open?text=%s",
		url.QueryEscape(prompt),
	)

	if folder != "" {
		deeplink += fmt.Sprintf("&folder=%s", url.QueryEscape(folder))
	}

	return openURL(deeplink)
}

// IsInstalled 检测 Cursor 桌面应用是否已安装
func (a *CursorAdapter) IsInstalled(_ context.Context) bool {
	return isAppInstalled("cursor", "cursor://")
}

// openURL 跨平台打开 URL / 自定义协议
func openURL(rawURL string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", rawURL).Run()
	case "linux":
		return exec.Command("xdg-open", rawURL).Run()
	case "windows":
		return exec.Command("cmd", "/c", "start", rawURL).Run()
	default:
		return fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
	}
}

// isAppInstalled 检测桌面应用是否已安装
// macOS: 检查 /Applications 或 ~/Applications 下是否存在对应的 .app
// Linux: 通过 xdg-settings 检查默认应用
func isAppInstalled(appName, urlScheme string) bool {
	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		appNameCap := capitalize(appName)
		appPaths := []string{
			"/Applications/" + appNameCap + ".app",
			filepath.Join(home, "Applications", appNameCap+".app"),
		}
		for _, p := range appPaths {
			if _, err := os.Stat(p); err == nil {
				return true
			}
		}
		// 降级：尝试通过打开 deeplink 验证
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

func capitalize(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// defaultWaitTimeout 等待 GUI 应用启动的单次超时时间
const defaultWaitTimeout = 15 * time.Second

// waitForProcess 轮询检测进程是否已启动，在超时窗口内每 3s 检测一次。
// 检测到进程立即返回 nil，超时则返回 error。
func waitForProcess(pattern string, timeout time.Duration) error {
	if isProcessRunning(pattern) {
		return nil
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		time.Sleep(3 * time.Second)
		if isProcessRunning(pattern) {
			return nil
		}
	}
	return fmt.Errorf("等待进程 %q 启动超时（%v）", pattern, timeout)
}

// wakeAndWait 通过 URL scheme 唤醒 GUI 应用，并轮询等待进程就绪。
// 首次超时后自动重试一次（兜底），两次均失败才返回 error。
func wakeAndWait(processPattern, urlScheme string) error {
	// 第一次唤醒
	if err := openURL(urlScheme); err != nil {
		return err
	}
	if err := waitForProcess(processPattern, defaultWaitTimeout); err == nil {
		return nil
	}
	// 兜底：重试一次唤醒
	if err := openURL(urlScheme); err != nil {
		return err
	}
	if err := waitForProcess(processPattern, defaultWaitTimeout); err != nil {
		return fmt.Errorf("%s 启动失败: %w", processPattern, err)
	}
	return nil
}
