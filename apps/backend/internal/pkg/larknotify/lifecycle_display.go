package larknotify

import (
	"strings"
	"time"
)

// LifecycleStatusKind 用于将原始状态映射为展示文案。
type LifecycleStatusKind string

const (
	StatusKindRequirementDB LifecycleStatusKind = "requirement_db" // ACTIVE / DONE / TERMINATED
	StatusKindCard          LifecycleStatusKind = "card"           // pending / active / ...
	StatusKindTask          LifecycleStatusKind = "task"           // created / running / ...
)

// FormatRequirementDBStatus 需求表 status 字段展示。
func FormatRequirementDBStatus(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "ACTIVE":
		return "🟢 进行中"
	case "DONE":
		return "✅ 已完成"
	case "TERMINATED":
		return "⛔ 已终止"
	default:
		if s := strings.TrimSpace(raw); s != "" {
			return "📌 " + s
		}
		return "—"
	}
}

// FormatCardStatus 卡片状态（小写枚举）。
func FormatCardStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending":
		return "⏳ 待开始"
	case "active":
		return "🟢 进行中"
	case "done":
		return "✅ 已完成"
	case "skipped":
		return "⏭️ 已跳过"
	default:
		if s := strings.TrimSpace(raw); s != "" {
			return "📌 " + s
		}
		return "—"
	}
}

// FormatTaskStatus 任务运行时状态。
func FormatTaskStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "created":
		return "🆕 已创建"
	case "opened":
		return "📂 已打开"
	case "running":
		return "🔄 运行中"
	case "failed":
		return "❌ 失败"
	case "stopped":
		return "⏹️ 已停止"
	case "completed":
		return "✅ 已完成"
	case "pending":
		return "⏳ 待执行"
	default:
		if s := strings.TrimSpace(raw); s != "" {
			return "📌 " + s
		}
		return "—"
	}
}

// FormatRequirementDBStatusPlain 需求表 status 字段展示（纯文本，无 emoji）。
func FormatRequirementDBStatusPlain(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "ACTIVE":
		return "进行中"
	case "DONE":
		return "已完成"
	case "TERMINATED":
		return "已终止"
	default:
		if s := strings.TrimSpace(raw); s != "" {
			return s
		}
		return "—"
	}
}

// FormatCardStatusPlain 卡片状态（纯文本，无 emoji）。
func FormatCardStatusPlain(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending":
		return "待开始"
	case "active":
		return "进行中"
	case "done":
		return "已完成"
	case "skipped":
		return "已跳过"
	default:
		if s := strings.TrimSpace(raw); s != "" {
			return s
		}
		return "—"
	}
}

// FormatTaskStatusPlain 任务状态（纯文本，无 emoji）。
func FormatTaskStatusPlain(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "created":
		return "已创建"
	case "opened":
		return "已打开"
	case "running":
		return "运行中"
	case "failed":
		return "失败"
	case "stopped":
		return "已停止"
	case "completed":
		return "已完成"
	case "pending":
		return "待执行"
	default:
		if s := strings.TrimSpace(raw); s != "" {
			return s
		}
		return "—"
	}
}

func formatStatusByKind(kind LifecycleStatusKind, raw string) string {
	switch kind {
	case StatusKindCard:
		return FormatCardStatus(raw)
	case StatusKindTask:
		return FormatTaskStatus(raw)
	default:
		return FormatRequirementDBStatus(raw)
	}
}

// FormatUpdateTime 格式化更新时间（GMT+8 时区）
func FormatUpdateTime(t time.Time) string {
	// 转换为 GMT+8 时区
	gmt8 := time.FixedZone("GMT+8", 8*3600)
	localTime := t.In(gmt8)
	return localTime.Format("2006-01-02 15:04:05 (GMT+8)")
}
