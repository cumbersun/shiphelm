package adapter

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

func focusTerminal(ctx context.Context, taskID string) error {
	title := "AICP " + taskID
	switch runtime.GOOS {
	case "darwin":
		script := `on run argv
set targetTitle to item 1 of argv
tell application "Terminal"
  repeat with terminalWindow in windows
    if name of terminalWindow contains targetTitle then
      set index of terminalWindow to 1
      activate
      return
    end if
  end repeat
end tell
error "target terminal window not found"
end run`
		return exec.CommandContext(ctx, "osascript", "-e", script, title).Run()
	case "linux":
		if _, err := exec.LookPath("wmctrl"); err != nil {
			return fmt.Errorf("当前终端不支持会话聚焦")
		}
		if err := exec.CommandContext(ctx, "wmctrl", "-a", title).Run(); err != nil {
			return fmt.Errorf("未找到任务 %s 的终端窗口", taskID)
		}
		return nil
	case "windows":
		script := "param([string]$title); if (-not (New-Object -ComObject WScript.Shell).AppActivate($title)) { exit 1 }"
		return exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", script, title).Run()
	default:
		return fmt.Errorf("当前系统不支持终端会话聚焦")
	}
}
