package provider

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"syscall"
	"unicode"
)

var diagnosticRedactions = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s<>"']+`),
	regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[^\s,;"']+`),
	regexp.MustCompile(`(?i)["']?(?:[a-z_]*(?:token|api[_-]?key|secret|password)|authorization|cookie)["']?\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;]+)`),
	regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]+|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)`),
}
var diagnosticANSI = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
var diagnosticSensitiveKey = regexp.MustCompile(`(?i)token|api[_-]?key|secret|password|authorization|cookie|credential`)

// Redact structured values before JSON encoding: secrets can be objects/arrays,
// and escaping a string first can hide credential boundaries from text redaction.
func sanitizeProviderErrorData(value any) any {
	switch value := value.(type) {
	case map[string]any:
		clean := make(map[string]any, len(value))
		for key, item := range value {
			if diagnosticSensitiveKey.MatchString(key) {
				clean[key] = "[REDACTED]"
			} else {
				clean[sanitizeProviderDiagnostic(key)] = sanitizeProviderErrorData(item)
			}
		}
		return clean
	case []any:
		clean := make([]any, len(value))
		for i, item := range value {
			clean[i] = sanitizeProviderErrorData(item)
		}
		return clean
	case string:
		return sanitizeProviderDiagnostic(value)
	default:
		return value
	}
}

// Only structured provider errors are retained. Arbitrary stderr is classified
// locally, never copied into diagnostics: it can contain prompts and file data.
func sanitizeProviderDiagnostic(message string) string {
	message = diagnosticANSI.ReplaceAllString(message, "")
	for _, pattern := range diagnosticRedactions {
		message = pattern.ReplaceAllString(message, "[REDACTED]")
	}
	message = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, message)
	runes := []rune(message)
	if len(runes) > 2048 {
		message = string(runes[:2048]) + "…（已截断）"
	}
	return message
}

func stderrFailureSummary(data []byte) (string, string) {
	code := providerExecutionFailureCategory(string(data))
	labels := map[string]string{
		"provider_authentication_required": "CLI 诊断：登录凭据无效或已过期",
		"provider_quota_exhausted":         "CLI 诊断：可用额度已耗尽",
		"provider_insufficient_balance":    "CLI 诊断：账户余额不足",
		"provider_rate_limited":            "CLI 诊断：请求受到限流",
		"provider_model_unavailable":       "CLI 诊断：模型不可用",
		"provider_permission_denied":       "CLI 诊断：访问权限不足",
		"provider_network_error":           "CLI 诊断：网络连接失败",
		"provider_timeout":                 "CLI 诊断：请求超时",
	}
	return code, labels[code]
}

func providerExitDetail(state *os.ProcessState) string {
	if state == nil {
		return "退出状态未知"
	}
	detail := fmt.Sprintf("退出码 %d", state.ExitCode())
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		detail += "，终止信号 " + status.Signal().String()
	}
	return detail
}

// Extended execution diagnostics apply to Cursor/Codex. Other adapters retain
// their own authentication handling and safe error-message policies.
func providerExecutionFailureCategory(message string) string {
	if code := providerFailureCategory(message); code != "" {
		return code
	}
	for _, rule := range []struct{ code, pattern string }{
		{"provider_authentication_required", "(?i)unauthorized|authentication|not logged in|login[_ ](?:required|expired)|invalid[_ ]api[_ ]key|(?:access|refresh|oauth)[_ ]token.{0,60}(?:expired|invalid|revoked)|(?:refresh|expired|invalid).{0,30}token|登录|认证|\\b401\\b"},
		{"provider_permission_denied", "(?i)permission denied|operation not permitted|access denied"},
		{"provider_timeout", "(?i)timeout|timed out|超时"},
		{"provider_network_error", "(?i)connection refused|connection reset|network|enotfound|stream disconnected|连接失败"},
	} {
		if regexp.MustCompile(rule.pattern).MatchString(message) {
			return rule.code
		}
	}
	return ""
}
