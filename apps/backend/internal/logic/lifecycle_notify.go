package logic

import (
	"fmt"
	"strings"
)

// notifyCheatsheetLine 文末「编号速查」，parts 为已含前缀的编号（如 REQ-…、TASK-…）；全空则返回空串。
func notifyCheatsheetLine(parts ...string) string {
	var seg []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			seg = append(seg, p)
		}
	}
	if len(seg) == 0 {
		return ""
	}
	return "📋 编号速查：" + strings.Join(seg, " ｜ ")
}

// formatLifecycleCardPatchActionLine 卡片 PATCH 飞书「操作」：承接标题区需求名，正文用「本需求」；1)2) 分行。
func formatLifecycleCardPatchActionLine(cardName, prevStatusZh, newStatusZh string) string {
	change := fmt.Sprintf("流程/阶段状态 %s → %s", prevStatusZh, newStatusZh)
	if prevStatusZh == newStatusZh {
		change = fmt.Sprintf("流程/阶段状态未变（仍为 %s）", newStatusZh)
	}
	return fmt.Sprintf(
		"1) 更新对象：本需求下的协作卡片「%s」\n2) 本次变更：%s",
		strings.TrimSpace(cardName),
		change,
	)
}

// projectNotifyLabel 返回项目名称；无法解析时不返回 UUID，避免群里出现看不懂的 ID。
func (l *LifecycleAPILogic) projectNotifyLabel(projectID string) string {
	if l == nil || l.svcCtx == nil {
		return ""
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return ""
	}
	n, _ := l.resolveProjectName(projectID)
	return strings.TrimSpace(n)
}
