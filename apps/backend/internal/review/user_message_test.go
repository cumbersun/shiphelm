package review

import "testing"

func TestUserFacingMessage(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		fallback string
		want     string
	}{
		{name: "historical English message", code: "AI_PROVIDER_ERROR", fallback: "Limen returned HTTP 500", want: "AI 执行失败，请重试"},
		{name: "missing result artifact", code: "AI_RESULT_FILE_MISSING", fallback: "missing artifact", want: "AI 审查已结束，但未找到结果文件，请重试"},
		{name: "result download failed", code: "AI_RESULT_FILE_READ_FAILED", fallback: "download failed", want: "AI 审查结果读取失败，请重试"},
		{name: "result download forbidden", code: "AI_RESULT_FILE_FORBIDDEN", fallback: "forbidden", want: "没有权限读取 AI 审查结果文件，请联系管理员"},
		{name: "result invalid after repair", code: "AI_RESULT_PARSE_FAILED", fallback: "invalid JSON", want: "AI 审查结果格式错误，自动修复后仍无法解析，请重新发起审查"},
		{name: "Limen timeout", code: "AI_LIMEN_REQUEST_TIMEOUT", fallback: "gateway timeout", want: "Limen AI 接口响应超时，请重试"},
		{name: "Limen forbidden", code: "AI_LIMEN_REQUEST_FORBIDDEN", fallback: "forbidden", want: "没有权限调用 AI 审查服务，请联系管理员"},
		{name: "Limen rate limited", code: "AI_LIMEN_RATE_LIMITED", fallback: "too many requests", want: "AI 请求过于频繁，请稍后重试"},
		{name: "Limen request rejected", code: "AI_LIMEN_REQUEST_REJECTED", fallback: "unprocessable", want: "AI 审查请求被拒绝，请联系管理员"},
		{name: "Limen service error", code: "AI_LIMEN_SERVICE_ERROR", fallback: "bad gateway", want: "Limen AI 服务异常，请重试"},
		{name: "platform execution timeout", code: "AI_EXECUTION_TIMEOUT", fallback: "deadline exceeded", want: "AI 审查已超过系统允许的最长执行时间，请重新发起审查"},
		{name: "provider busy interruption", code: "AI_LIMEN_INTERRUPTED", fallback: "provider interrupted", want: "AI 服务繁忙，本次审查已中断，请重新发起审查"},
		{name: "review execution not found", code: "REVIEW_EXECUTION_NOT_FOUND", fallback: "no attempt", want: "未找到该工作项的审查执行记录"},
		{name: "known review error", code: "REVIEW_ROUND_STALE", fallback: "review round changed concurrently", want: "当前审查轮次状态已变化，请刷新后重试"},
		{name: "contextual Chinese message", code: "VALIDATION_FAILED", fallback: "所属项目不存在", want: "所属项目不存在"},
		{name: "unknown internal message", code: "UNKNOWN_ERROR", fallback: "driver connection failed", want: "操作失败，请稍后重试"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := UserFacingMessage(test.code, test.fallback); got != test.want {
				t.Fatalf("UserFacingMessage(%q, %q) = %q, want %q", test.code, test.fallback, got, test.want)
			}
		})
	}
}

func TestLocalizedReviewErrorsDoNotMutateStoredValue(t *testing.T) {
	storedAttempt := &ReviewAttemptError{Code: "AI_CONFIG_ERROR", Message: "AI client is not configured", Retryable: true}
	localizedAttempt := LocalizeReviewAttemptError(storedAttempt)
	if localizedAttempt.Message != "AI 服务未配置，请联系管理员" {
		t.Fatalf("localized attempt message = %q", localizedAttempt.Message)
	}
	if storedAttempt.Message != "AI client is not configured" {
		t.Fatalf("stored attempt was mutated: %q", storedAttempt.Message)
	}

	storedQuality := &QualityReviewError{Code: "QUALITY_ARTIFACT_READ_FAILED", Message: "object storage failed", Retryable: true}
	localizedQuality := LocalizeQualityReviewError(storedQuality)
	if localizedQuality.Message != "最终产物读取失败，请重试" {
		t.Fatalf("localized quality message = %q", localizedQuality.Message)
	}
	if storedQuality.Message != "object storage failed" {
		t.Fatalf("stored quality error was mutated: %q", storedQuality.Message)
	}
}
