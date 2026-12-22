package review

import (
	"strings"
	"unicode"
)

var reviewUserMessages = map[string]string{
	"REVIEW_RECOVERY_CONFLICT":        "审查历史不满足安全恢复条件，请检查轮次关联和确认记录",
	"REVIEW_RECOVERY_NOT_ACTIVE":      "只有已重启且进行中的需求可以恢复信息审查",
	"REVIEW_CONTENT_CHANGED":          "需求标题或描述已在外侧修改，请刷新信息审查页并核对后重新确认",
	"REVIEW_SITES_CHANGED":            "所属站点已被修改，请刷新后重新确认",
	"REVIEW_INFO_FIELDS_CHANGED":      "分类、复杂度或所属端已被修改，请刷新后重新确认",
	"DATABASE_UNAVAILABLE":            "服务暂不可用，请稍后重试",
	"REVIEW_STORAGE_UNAVAILABLE":      "审查服务暂不可用，请稍后重试",
	"REVIEW_WORK_ITEM_NOT_FOUND":      "审查任务不存在",
	"REVIEW_EXECUTION_NOT_FOUND":      "未找到该工作项的审查执行记录",
	"REVIEW_TYPE_MISMATCH":            "审查任务类型不匹配",
	"REVIEW_TYPE_UNSUPPORTED":         "当前审查类型暂不支持",
	"REVIEW_FORBIDDEN":                "无权访问或操作该审查任务",
	"REQUIREMENT_NOT_FOUND":           "需求不存在",
	"REQUIREMENT_TERMINATED":          "需求已终止或删除，无法继续审查",
	"NOT_FOUND":                       "资源不存在",
	"INTERNAL_ERROR":                  "服务异常，请稍后重试",
	"VALIDATION_FAILED":               "参数校验失败，请检查后重试",
	"ROUND_ID_REQUIRED":               "缺少审查轮次 ID",
	"REVIEW_ROUND_NOT_FOUND":          "审查轮次不存在",
	"REVIEW_ROUND_CONFLICT":           "审查轮次已发生变化，请刷新后重试",
	"REVIEW_ROUND_STALE":              "当前审查轮次状态已变化，请刷新后重试",
	"REVIEW_INITIALIZATION_FAILED":    "审查任务初始化失败，请重试",
	"REVIEW_NOT_CURRENT":              "当前流程尚未进入该审查环节",
	"REVIEW_NOT_STARTED":              "审查节点完成后才能开始审查",
	"REVIEW_NODE_NOT_COMPLETED":       "请先完成审查节点再进行确认",
	"CONFIRMATION_RECOVERY_FAILED":    "确认状态恢复失败，请刷新后重试",
	"AI_CONFIG_ERROR":                 "AI 服务未配置，请联系管理员",
	"AI_THREAD_CREATE_FAILED":         "AI 审查会话创建失败，请重试",
	"AI_NETWORK_ERROR":                "AI 服务连接失败，请重试",
	"AI_PROVIDER_ERROR":               "AI 执行失败，请重试",
	"AI_RESPONSE_INVALID":             "AI 返回内容格式异常，请重试",
	"AI_RESULT_FILE_MISSING":          "AI 审查已结束，但未找到结果文件，请重试",
	"AI_RESULT_FILE_READ_FAILED":      "AI 审查结果读取失败，请重试",
	"AI_RESULT_FILE_FORBIDDEN":        "没有权限读取 AI 审查结果文件，请联系管理员",
	"AI_RESULT_PARSE_FAILED":          "AI 审查结果格式错误，自动修复后仍无法解析，请重新发起审查",
	"AI_LIMEN_REQUEST_TIMEOUT":        "Limen AI 接口响应超时，请重试",
	"AI_LIMEN_REQUEST_FORBIDDEN":      "没有权限调用 AI 审查服务，请联系管理员",
	"AI_LIMEN_RATE_LIMITED":           "AI 请求过于频繁，请稍后重试",
	"AI_LIMEN_REQUEST_REJECTED":       "AI 审查请求被拒绝，请联系管理员",
	"AI_LIMEN_SERVICE_ERROR":          "Limen AI 服务异常，请重试",
	"AI_LIMEN_INTERRUPTED":            "AI 服务繁忙，本次审查已中断，请重新发起审查",
	"AI_EXECUTION_TIMEOUT":            "AI 审查已超过系统允许的最长执行时间，请重新发起审查",
	"AI_TRIGGER_USER_MISSING":         "无法确认本次审查的触发用户，请重新发起审查",
	"AI_ATTEMPT_EXPIRED":              "AI 执行超过有效期，请重新审查",
	"AI_EXECUTION_IN_PROGRESS":        "AI 正在执行中，请稍候",
	"AI_ALREADY_SUCCEEDED":            "AI 已执行完成，无需重试",
	"AI_EXECUTION_REQUIRED":           "请等待 AI 执行成功后再确认",
	"QUALITY_EXECUTION_NOT_FOUND":     "质量审查执行记录不存在",
	"QUALITY_CYCLE_STALE":             "质量审查周期已变化，请刷新后重试",
	"QUALITY_ATTEMPT_RUNNING":         "质量审查正在执行中，请稍候",
	"QUALITY_ATTEMPT_MISSING":         "AI 执行记录缺失，请重试",
	"QUALITY_ATTEMPT_STALE":           "质量审查执行状态已变化，请刷新后重试",
	"QUALITY_ROUND_MISSING":           "当前审查轮次不存在，请重试",
	"QUALITY_ROUND_NOT_FOUND":         "审查轮次不存在",
	"QUALITY_RESULT_MISSING":          "当前没有可处理的审查结果",
	"QUALITY_NOT_RETRYABLE":           "当前审查任务不处于可重试状态",
	"QUALITY_MATERIAL_INSUFFICIENT":   "当前 PRD 信息不足，请补充或精简 PRD 后重试",
	"QUALITY_DOCUMENT_INVALID":        "PRD 无法读取或内容过大，请调整后重试",
	"QUALITY_ARTIFACT_READ_FAILED":    "最终产物读取失败，请重试",
	"QUALITY_ROUND_READ_FAILED":       "审查轮次读取失败，请重试",
	"QUALITY_SOURCE_INCOMPLETE":       "来源任务完成后才能进行质量审查",
	"QUALITY_SOURCE_NOT_FOUND":        "来源任务不存在",
	"QUALITY_SOURCE_RELATION_MISSING": "质量审查任务未关联来源任务",
	"QUALITY_REVIEW_NOT_FOUND":        "质量审查任务不存在",
	"QUALITY_FINDING_STALE":           "该问题已处理或状态已变化，请刷新后重试",
	"QUALITY_WRITEBACK_RUNNING":       "已有内容写入任务正在执行，请稍候",
	"QUALITY_WRITEBACK_STALE":         "内容写入状态已变化，请刷新后重试",
	"QUALITY_WRITEBACK_UNAVAILABLE":   "当前暂不支持内容写入，请稍后重试",
	"QUALITY_ARTIFACT_MISSING":        "当前没有可修改的最终产物",
	"QUALITY_ARTIFACT_STALE":          "最终产物已发生变化，请重新发起审查",
	"QUALITY_SUBMIT_STALE":            "审查轮次或最终产物已发生变化，请刷新",
	"QUALITY_ISSUES_PENDING":          "仍有问题未处理",
	"QUALITY_WRITE_MODE_MISMATCH":     "当前问题不支持此编辑方式",
	"QUALITY_FORMAT_UNSUPPORTED":      "只有 Markdown 格式的 PRD 支持在线编辑",
	"QUALITY_CONTENT_UNCHANGED":       "PRD 内容未发生变化",
	"QUALITY_REASON_REQUIRED":         "不适用原因不能为空",
	"QUALITY_PATCH_INVALID":           "修改内容无效，请检查后重试",
	"QUALITY_LARK_LINK_INVALID":       "飞书链接无效或不受支持",
	"QUALITY_LARK_SOURCE_AMBIGUOUS":   "存在多个显式 PRD 飞书链接，请只保留一个后再审查",
	"QUALITY_LARK_READ_FORBIDDEN":     "没有飞书文档读权限，请先开通后重试",
	"QUALITY_LARK_WRITE_AUTH_REQUIRED": "请先完成飞书写权限授权",
	"QUALITY_LARK_REVISION_STALE":     "飞书文档内容已变化，请刷新后重评",
	"QUALITY_LARK_BLOCK_NOT_FOUND":    "飞书定位块不存在",
	"QUALITY_LARK_PATCH_UNSUPPORTED":  "当前飞书对象不支持自动写回",
	"QUALITY_LARK_OAUTH_UNAVAILABLE":  "飞书写权限未配置，请联系管理员",
	"QUALITY_LARK_OAUTH_STATE_INVALID": "飞书授权状态无效或已过期，请重新发起授权",
	"QUALITY_LARK_API":                "飞书接口调用失败，请重试",
	"QUALITY_SOURCE_CHANGED":          "来源任务已发生变化，请重新发起审查",
}

// UserFacingMessage converts review errors to stable Chinese copy. Existing
// Chinese messages are preserved so contextual validation feedback remains
// useful, while historical English messages are normalized by their code.
func UserFacingMessage(code, fallback string) string {
	fallback = strings.TrimSpace(fallback)
	if containsHan(fallback) {
		return fallback
	}
	if message, ok := reviewUserMessages[strings.ToUpper(strings.TrimSpace(code))]; ok {
		return message
	}
	return "操作失败，请稍后重试"
}

func LocalizeReviewAttemptError(value *ReviewAttemptError) *ReviewAttemptError {
	if value == nil {
		return nil
	}
	localized := *value
	localized.Message = UserFacingMessage(localized.Code, localized.Message)
	return &localized
}

func LocalizeQualityReviewError(value *QualityReviewError) *QualityReviewError {
	if value == nil {
		return nil
	}
	localized := *value
	localized.Message = UserFacingMessage(localized.Code, localized.Message)
	return &localized
}

func containsHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}
