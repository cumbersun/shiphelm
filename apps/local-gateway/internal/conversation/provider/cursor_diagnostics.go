package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"
)

// Drain stderr without persisting arbitrary CLI output (which may contain auth
// credentials). Only a bounded tail and an allowlisted diagnosis are retained.
type cursorStderrTail struct{ data []byte }

func (b *cursorStderrTail) Write(p []byte) (int, error) {
	n := len(p)
	const limit = 8192
	if len(p) >= limit {
		b.data = append(b.data[:0], p[len(p)-limit:]...)
	} else {
		b.data = append(b.data, p...)
		if len(b.data) > limit {
			b.data = append([]byte(nil), b.data[len(b.data)-limit:]...)
		}
	}
	return n, nil
}
func (b *cursorStderrTail) remedy() string {
	text := strings.ToLower(string(b.data))
	switch {
	case strings.Contains(text, "authentication"), strings.Contains(text, "unauthorized"), strings.Contains(text, "not logged in"), strings.Contains(text, "login required"):
		return "请在本机检查 Cursor CLI 登录状态后重试。"
	case strings.Contains(text, "permission denied"), strings.Contains(text, "operation not permitted"):
		return "请检查 macOS 文件访问权限和工作目录权限后重试。"
	case strings.Contains(text, "connection refused"), strings.Contains(text, "network"), strings.Contains(text, "timed out"), strings.Contains(text, "enotfound"):
		return "请检查本机网络和 Cursor 服务连接后重试。"
	default:
		return "请在本机检查 Cursor CLI 状态后重试。"
	}
}
func cursorPhase(phase int) string {
	switch phase {
	case 1:
		return "初始化"
	case 2:
		return "认证"
	case 3:
		return "恢复会话"
	case 4:
		return "选择模型"
	default:
		return "执行"
	}
}
func cursorApprovalDetails(call map[string]any, workspace string) map[string]any {
	details := map[string]any{"provider": "cursor", "action": call["title"], "cwd": workspace}
	if call["kind"] == "execute" {
		details["command"] = call["title"]
		delete(details, "action")
	}
	if raw, ok := call["rawInput"].(map[string]any); ok {
		if command, ok := raw["command"].(string); ok {
			details["command"] = command
		}
	}
	clip := func(value any) string {
		text, _ := value.(string)
		if len(text) > 2048 {
			end := 2048
			for !utf8.RuneStart(text[end]) {
				end--
			}
			details["truncated"] = "部分变更未显示，请在本机核对完整内容后再批准"
			return text[:end] + "…"
		}
		return text
	}
	for _, field := range []string{"locations", "content"} {
		entries, _ := call[field].([]any)
		items := []any{}
		key := field
		if field == "content" {
			key = "changes"
		}
		for _, entry := range entries {
			value, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			item := map[string]any{}
			for _, name := range []string{"path", "oldText", "newText"} {
				if value[name] != nil {
					item[name] = clip(value[name])
				}
			}
			if len(item) == 0 {
				continue
			}
			details[key] = append(items, item)
			encoded, _ := json.Marshal(details)
			if len(encoded) > 24*1024 {
				details[key] = items
				details["truncated"] = "部分变更未显示，请在本机核对完整内容后再批准"
				break
			}
			items = append(items, item)
		}
	}
	return details
}

// Stable allowlisted codes cross the wire; raw CLI errors and stderr stay local.
type cursorProbeError struct {
	code  string
	cause error
}

func (e *cursorProbeError) Error() string { return "Cursor environment check: " + e.code }
func (e *cursorProbeError) Unwrap() error { return e.cause }
func cursorProbeCode(err error, fallback string) string {
	var probe *cursorProbeError
	if errors.As(err, &probe) {
		return probe.code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "probe_timeout"
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return "cli_not_found"
	}
	if errors.Is(err, os.ErrPermission) {
		return "permission_denied"
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return cursorStderrCode(exit.Stderr, fallback)
	}
	return fallback
}
func cursorStderrCode(data []byte, fallback string) string {
	text := strings.ToLower(string(data))
	switch {
	case strings.Contains(text, "permission denied"), strings.Contains(text, "operation not permitted"):
		return "permission_denied"
	case strings.Contains(text, "authentication"), strings.Contains(text, "unauthorized"), strings.Contains(text, "not logged in"), strings.Contains(text, "login required"):
		return "login_required"
	case strings.Contains(text, "network"), strings.Contains(text, "connection refused"), strings.Contains(text, "enotfound"):
		return "network_error"
	}
	return fallback
}
func cursorProbeFailure(ctx context.Context, err error, fallback string) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return &cursorProbeError{code: cursorProbeCode(err, fallback), cause: err}
}
