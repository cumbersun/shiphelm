package adapter

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// CodexGUIAdapter OpenAI Codex 桌面应用适配器，通过 deeplink 唤起
type CodexGUIAdapter struct {
	WorkingDir string
}

func (a *CodexGUIAdapter) Launch(_ context.Context, _ string, prompt string, folder string) error {
	return a.launch(prompt, folder)
}

// LaunchWithSession 打开新对话，并等待 Codex 将带 task ID 的 prompt 写入本地会话索引。
// 会话索引稍后才落盘时返回空 ID，但不会把已经成功打开的平台任务误判为失败。
func (a *CodexGUIAdapter) LaunchWithSession(ctx context.Context, taskID, prompt string, folder string) (string, error) {
	if err := a.launch(prompt, folder); err != nil {
		return "", err
	}

	return waitForCodexSession(ctx, taskID, 10*time.Second), nil
}

func (a *CodexGUIAdapter) launch(prompt string, folder string) error {
	needWarmup := !isProcessRunning("Codex")

	// Codex 未在线时，唤醒并等待就绪（内置一次兜底重试）
	if needWarmup {
		if err := wakeAndWait("Codex", "codex://"); err != nil {
			return err
		}
		// 进程就绪后，UI 仍需额外时间初始化。等待后再发送带 prompt 的 deeplink，
		// 避免 deeplink 在 UI 未就绪时被丢弃导致 prompt 空白。
		time.Sleep(3 * time.Second)
	}

	workspacePath := a.WorkingDir
	if folder != "" {
		workspacePath = folder
	}
	deeplink, err := codexNewThreadDeeplink(prompt, workspacePath)
	if err != nil {
		return err
	}
	return openURL(deeplink)
}

// RestoreDraft 恢复首次启动时的同一份 Codex 草稿。
// prompt 尚未发送时 Codex 不会创建 thread，因此此时无法使用 threads/{id} 精确聚焦。
func (a *CodexGUIAdapter) RestoreDraft(_ context.Context, _ string, prompt string, folder string) error {
	return a.launch(prompt, folder)
}

func codexNewThreadDeeplink(prompt, folder string) (string, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return "", fmt.Errorf("Codex 草稿 prompt 为空")
	}
	params := url.Values{}
	params.Set("prompt", prompt)
	if folder != "" {
		params.Set("path", folder)
	}
	return fmt.Sprintf("codex://new?%s", params.Encode()), nil
}

// ResolveSession 从 Codex App Server 的本地会话索引中找到包含稳定 task ID 的对话。
func (a *CodexGUIAdapter) ResolveSession(ctx context.Context, taskID string) (string, error) {
	return resolveCodexThread(ctx, taskID)
}

func (a *CodexGUIAdapter) ValidateSession(ctx context.Context, sessionID string) error {
	return validateCodexThread(ctx, sessionID)
}

// FocusSession 使用 Codex Desktop 自身的 thread deeplink 精确打开原对话。
func (a *CodexGUIAdapter) FocusSession(_ context.Context, _ string, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || strings.ContainsAny(sessionID, "/?#") {
		return fmt.Errorf("Codex 会话 ID 无效")
	}
	return openURL("codex://threads/" + url.PathEscape(sessionID))
}

// PromptSession 使用 Codex Desktop 的已有 thread deeplink 打开原对话，
// 并把本次 prompt 预填到原对话输入框，不创建第二个会话。
func (a *CodexGUIAdapter) PromptSession(_ context.Context, _ string, sessionID, prompt, _ string) error {
	deeplink, err := codexSessionPromptDeeplink(sessionID, prompt)
	if err != nil {
		return err
	}
	return openURL(deeplink)
}

func codexSessionPromptDeeplink(sessionID, prompt string) (string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || strings.ContainsAny(sessionID, "/?#") {
		return "", fmt.Errorf("Codex 会话 ID 无效")
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return "", fmt.Errorf("Codex 续执行 prompt 为空")
	}

	params := url.Values{}
	params.Set("prompt", prompt)
	return fmt.Sprintf("codex://threads/%s?%s", url.PathEscape(sessionID), params.Encode()), nil
}

// Focus 是没有可解析 thread ID 时的兼容降级，只聚焦应用本身。
func (a *CodexGUIAdapter) Focus(_ context.Context, _ string) error {
	if !isProcessRunning("Codex") {
		return fmt.Errorf("Codex GUI 会话已不可用")
	}
	return openURL("codex://")
}

// IsInstalled 检测 Codex 桌面应用是否已安装
func (a *CodexGUIAdapter) IsInstalled(_ context.Context) bool {
	return isAppInstalled("codex", "codex://")
}
