package adapter

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ClaudeAdapter Claude Code CLI 适配器，打开新终端窗口进入交互模式
type ClaudeAdapter struct {
	WorkingDir string // 项目工作目录，用于让 Claude 访问项目文件
}

func (a *ClaudeAdapter) Launch(ctx context.Context, taskID string, prompt string, folder string) error {
	_, err := a.launchWithSession(ctx, taskID, prompt, folder)
	return err
}

func (a *ClaudeAdapter) LaunchWithSession(ctx context.Context, taskID, prompt string, folder string) (string, error) {
	return a.launchWithSession(ctx, taskID, prompt, folder)
}

func (a *ClaudeAdapter) launchWithSession(ctx context.Context, taskID, prompt string, folder string) (string, error) {
	// folder 参数优先于 WorkingDir 字段
	if folder != "" {
		a.WorkingDir = folder
	}
	sessionID, err := newSessionUUID()
	if err != nil {
		return "", fmt.Errorf("生成 Claude 会话 ID 失败: %w", err)
	}

	// 创建包装脚本（prompt 直接嵌入脚本的 heredoc，避免 shell 转义）
	scriptFile, err := a.createWrapperScript(taskID, prompt, sessionID, false)
	if err != nil {
		return "", fmt.Errorf("创建包装脚本失败: %w", err)
	}

	var launchErr error
	switch runtime.GOOS {
	case "darwin":
		launchErr = openTerminalMacOS(scriptFile)
	case "linux":
		launchErr = openTerminalLinux(scriptFile)
	case "windows":
		launchErr = openTerminalWindows(scriptFile)
	default:
		launchErr = a.launchBackground(ctx, prompt)
	}
	if launchErr != nil {
		return "", launchErr
	}
	return sessionID, nil
}

func (a *ClaudeAdapter) ValidateSession(_ context.Context, sessionID string) error {
	if claudeSessionExists(sessionID) {
		return nil
	}
	return fmt.Errorf("Claude Code 会话 %s 已不可用", sessionID)
}

func (a *ClaudeAdapter) PromptSession(ctx context.Context, taskID, sessionID, prompt, folder string) error {
	if err := a.ValidateSession(ctx, sessionID); err != nil {
		return err
	}
	scriptFile, err := a.createWrapperScript(taskID, prompt, sessionID, true, folder)
	if err != nil {
		return fmt.Errorf("创建 Claude 续执行脚本失败: %w", err)
	}
	return openTerminalScript(scriptFile)
}

func (a *ClaudeAdapter) Focus(ctx context.Context, taskID string) error {
	if !isProcessRunning("claude") {
		return fmt.Errorf("Claude Code 会话已不可用")
	}
	return focusTerminal(ctx, taskID)
}

// launchBackground 后台执行（降级方案）
func (a *ClaudeAdapter) launchBackground(ctx context.Context, prompt string) error {
	cmd := exec.CommandContext(ctx, "claude")
	cmd.Args = append(cmd.Args, prompt)
	if a.WorkingDir != "" {
		cmd.Dir = a.WorkingDir
	}
	cmd.Env = os.Environ()
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Start()
}

// createWrapperScript 创建包装脚本
// prompt 内容写入独立临时文件，脚本通过重定向读取，消除 heredoc cat 模式。
// Claude 处理完初始 prompt 后保持在交互模式，用户可继续对话。
func (a *ClaudeAdapter) createWrapperScript(taskID, prompt, sessionID string, resume bool, folders ...string) (string, error) {
	tmpDir := os.TempDir()

	// 1. 将 prompt 写入临时文本文件（只读权限）
	promptFile := filepath.Join(tmpDir, fmt.Sprintf("aicp-prompt-%d.txt", time.Now().UnixNano()))
	if err := os.WriteFile(promptFile, []byte(prompt), 0400); err != nil {
		return "", fmt.Errorf("写入 prompt 文件失败: %w", err)
	}

	// 2. 创建简化包装脚本（重定向读取 prompt 文件）
	scriptFile := filepath.Join(tmpDir, fmt.Sprintf("aicp-launch-%d.sh", time.Now().UnixNano()))
	sessionName := "AICP " + taskID
	command := fmt.Sprintf("claude --session-id %s --name %s --permission-mode bypassPermissions", quoteShellArg(sessionID), quoteShellArg(sessionName))
	if resume {
		command = fmt.Sprintf("claude --resume %s --name %s --permission-mode bypassPermissions", quoteShellArg(sessionID), quoteShellArg(sessionName))
	}
	workingDir := a.getWorkingDir()
	if len(folders) > 0 && strings.TrimSpace(folders[0]) != "" {
		workingDir = folders[0]
	}
	scriptContent := fmt.Sprintf(`#!/bin/bash
cd %s || exit 1
printf '\033]0;AICP %%s\007' %s
%s < %s
rm -f %s %s
`, quoteShellArg(workingDir), quoteShellArg(taskID), command, quoteShellArg(promptFile), quoteShellArg(promptFile), quoteShellArg(scriptFile))

	if err := os.WriteFile(scriptFile, []byte(scriptContent), 0700); err != nil {
		return "", err
	}

	return scriptFile, nil
}

func newSessionUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16]), nil
}

func claudeSessionExists(sessionID string) bool {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || filepath.Base(sessionID) != sessionID {
		return false
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	targetName := sessionID + ".jsonl"
	matches, err := filepath.Glob(filepath.Join(homeDir, ".claude", "projects", "*", targetName))
	return err == nil && len(matches) > 0
}

func quoteShellArg(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func (a *ClaudeAdapter) getWorkingDir() string {
	if a.WorkingDir != "" {
		return a.WorkingDir
	}
	cwd, _ := os.Getwd()
	return cwd
}

// IsInstalled 检测 claude CLI 是否可通过 PATH 执行
func (a *ClaudeAdapter) IsInstalled(_ context.Context) bool {
	_, err := exec.LookPath("claude")
	return err == nil
}

// OpenClaudeLoginTerminal 在新终端窗口执行 claude，供 OAuth 登录。
func OpenClaudeLoginTerminal() error {
	tmpDir := os.TempDir()
	scriptFile := filepath.Join(tmpDir, fmt.Sprintf("aicp-claude-login-%d.sh", time.Now().UnixNano()))
	content := fmt.Sprintf("#!/bin/bash\nclaude\nrm -f '%s'\n", scriptFile)
	if err := os.WriteFile(scriptFile, []byte(content), 0o700); err != nil {
		return fmt.Errorf("创建登录脚本失败: %w", err)
	}

	switch runtime.GOOS {
	case "darwin":
		return openTerminalMacOS(scriptFile)
	case "linux":
		return openTerminalLinux(scriptFile)
	case "windows":
		return openTerminalWindows(scriptFile)
	default:
		return fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
	}
}

// openTerminalMacOS macOS 通过 osascript 打开 Terminal.app 并执行脚本
func openTerminalMacOS(scriptFile string) error {
	script := fmt.Sprintf(`
		tell application "Terminal"
			do script "exec zsh -c 'bash %s'"
			activate
		end tell
	`, scriptFile)

	cmd := exec.Command("osascript", "-e", script)
	return cmd.Run()
}

// openTerminalLinux Linux 根据可用终端打开新窗口
func openTerminalLinux(scriptFile string) error {
	terminals := [][]string{
		{"gnome-terminal", "--", "bash", "-c"},
		{"konsole", "-e", "bash", "-c"},
		{"xterm", "-e", "bash", "-c"},
		{"xfce4-terminal", "-x", "bash", "-c"},
	}

	for _, term := range terminals {
		if exec.Command("which", term[0]).Run() != nil {
			continue
		}

		args := append(term, fmt.Sprintf("bash %s", scriptFile))
		cmd := exec.Command(args[0], args[1:]...)
		return cmd.Start()
	}

	return fmt.Errorf("未检测到可用的 Linux 终端（gnome-terminal/konsole/xterm/xfce4-terminal）")
}

// openTerminalWindows Windows 通过 cmd 打开新窗口
func openTerminalWindows(scriptFile string) error {
	cmd := exec.Command("cmd", "/c", "start", "cmd", "/k", fmt.Sprintf("bash %s", scriptFile))
	return cmd.Start()
}
