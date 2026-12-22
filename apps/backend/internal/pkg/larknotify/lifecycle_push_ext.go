package larknotify

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
)

// buildRequirementStatusPostRows 构建新模板的富文本行（使用 post 消息格式）
func buildRequirementStatusPostRows(cfg *config.Config, p LifecyclePush, requirementID string) [][]postItemJSON {
	var rows [][]postItemJSON

	detailURL := RequirementBoardURL(cfg, requirementID)
	// 1. 标题：Gate-RDJ・需求・#REQ-xxx【需求标题】以下节点状态变更
	titleLine := buildRequirementStatusTitle(p, detailURL)
	rows = append(rows, []postItemJSON{{Tag: "text", Text: titleLine}})

	// 2. 操作人（使用文本@）
	operatorText := "未设置"
	if p.OperatorUserID != "" && p.OperatorUsername != "" {
		// 飞书 post 消息不支持 at 标签，使用文本格式
		operatorText = "@" + p.OperatorUsername
	} else if p.OperatorUsername != "" {
		operatorText = "@" + p.OperatorUsername
	}
	rows = append(rows, []postItemJSON{{Tag: "text", Text: "操作人：" + operatorText}})

	// 3. 节点名称
	if p.NodeName != "" {
		rows = append(rows, []postItemJSON{{Tag: "text", Text: "节点名称：" + p.NodeName}})
	}

	// 4. 状态流转
	if p.PrevStatus != "" && p.NewStatus != "" {
		statusLine := fmt.Sprintf("状态：%s 👉 %s", p.PrevStatus, p.NewStatus)
		rows = append(rows, []postItemJSON{{Tag: "text", Text: statusLine}})
	}

	// 5. 当前负责人
	assigneeText := "未设置"
	if p.AssigneeUserID != "" && p.AssigneeDisplay != "" {
		assigneeText = "@" + p.AssigneeDisplay
	} else if p.AssigneeDisplay != "" {
		assigneeText = "@" + p.AssigneeDisplay
	}
	rows = append(rows, []postItemJSON{{Tag: "text", Text: "当前负责人：" + assigneeText}})

	// 6. 更新人
	updaterText := "未设置"
	if p.OperatorUserID != "" && p.OperatorUsername != "" {
		updaterText = "@" + p.OperatorUsername
	} else if p.OperatorUsername != "" {
		updaterText = "@" + p.OperatorUsername
	}
	rows = append(rows, []postItemJSON{{Tag: "text", Text: "更新人：" + updaterText}})

	// 7. 更新时间
	if p.UpdateTime != "" {
		rows = append(rows, []postItemJSON{{Tag: "text", Text: "更新时间：" + p.UpdateTime}})
	}

	// 8. 关注人（多个@）
	if p.FollowerUserIDs != nil && len(p.FollowerUserIDs) > 0 {
		// 这里无法使用 at 标签，只能显示文本
		followersText := "未设置"
		if p.FollowersDisplay != "" {
			followersText = p.FollowersDisplay
		}
		rows = append(rows, []postItemJSON{{Tag: "text", Text: "关注人：" + followersText}})
	} else {
		rows = append(rows, []postItemJSON{{Tag: "text", Text: "关注人：未设置"}})
	}

	// 9. 空行
	rows = append(rows, []postItemJSON{{Tag: "text", Text: ""}})

	// 10. 温馨提示
	rows = append(rows, []postItemJSON{{Tag: "text", Text: "当前需求更新至最新状态，请及时关注，有问题请及时沟通～"}})

	return rows
}

// buildRequirementStatusTitle 构建新模板的标题
func buildRequirementStatusTitle(p LifecyclePush, requirementDetailUrl string) string {
	var parts []string

	// 需求编号和标题
	if p.RequirementNo != "" && p.RequirementTitle != "" {
		parts = append(parts, fmt.Sprintf("Gate-RDJ・需求・#%s\n<a href='%s'>%s</a>", p.RequirementNo, requirementDetailUrl, p.RequirementTitle))
	} else if p.RequirementTitle != "" {
		parts = append(parts, p.RequirementTitle)
	}

	// 添加"以下节点状态变更"后缀
	if p.NodeName != "" {
		parts = append(parts, "以下节点状态变更")
	}

	return strings.Join(parts, " ")
}

// buildOperatorLine 构建操作人行
func buildOperatorLine(username, displayName string) string {
	if username == "" && displayName == "" {
		return "操作人：未设置"
	}
	if username == "" {
		return "操作人：@" + displayName
	}
	return fmt.Sprintf("操作人：%s", formatUserMention(username, displayName))
}

// formatUserMention 格式化@提及（文本格式）
func formatUserMention(username, displayName string) string {
	if username == "" {
		return displayName
	}
	if displayName == "" {
		return "@" + username
	}
	return fmt.Sprintf("@%s（%s）", username, displayName)
}

// buildRequirementStatusFallbackPlain 构建新模板的纯文本降级
func buildRequirementStatusFallbackPlain(cfg *config.Config, p LifecyclePush, requirementID string) string {
	var b strings.Builder

	// 标题
	detailURL := RequirementBoardURL(cfg, requirementID)

	titleLine := buildRequirementStatusTitle(p, detailURL)
	b.WriteString(titleLine)
	b.WriteString("\n\n")

	// 操作人
	operatorLine := buildOperatorLine(p.OperatorUsername, p.OperatorDisplayName)
	b.WriteString(operatorLine)
	b.WriteString("\n\n")

	// 节点名称
	if p.NodeName != "" {
		b.WriteString("节点名称：")
		b.WriteString(p.NodeName)
		b.WriteString("\n\n")
	}

	// 状态
	if p.PrevStatus != "" && p.NewStatus != "" {
		b.WriteString(fmt.Sprintf("状态：%s 👉 %s\n\n", p.PrevStatus, p.NewStatus))
	}

	// 负责人
	assigneeText := p.AssigneeDisplay
	if assigneeText == "" {
		assigneeText = "未设置"
	}
	b.WriteString("当前负责人：")
	b.WriteString(assigneeText)
	b.WriteString("\n\n")

	// 更新人
	if p.OperatorUsername != "" && p.OperatorDisplayName != "" {
		b.WriteString("更新人：")
		b.WriteString(formatUserMention(p.OperatorUsername, p.OperatorDisplayName))
		b.WriteString("\n\n")
	}

	// 更新时间
	if p.UpdateTime != "" {
		b.WriteString("更新时间：")
		b.WriteString(p.UpdateTime)
		b.WriteString("\n\n")
	}

	// 关注人
	followersText := p.FollowersDisplay
	if followersText == "" {
		followersText = "未设置"
	}
	b.WriteString("关注人：")
	b.WriteString(followersText)
	b.WriteString("\n\n")

	// 温馨提示
	b.WriteString("当前需求更新至最新状态，请及时关注，有问题请及时沟通～")

	return b.String()
}
