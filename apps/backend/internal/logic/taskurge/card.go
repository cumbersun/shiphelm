package taskurge

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type CardInput struct {
	OperatorName     string
	TaskTitle        string
	RequirementNo    string
	RequirementTitle string
	PlannedEndAt     *time.Time
	OpenURL          string
	CompleteURL      string
	Now              time.Time
}

func BuildCard(input CardInput) (string, error) {
	taskTitle := strings.TrimSpace(input.TaskTitle)
	if taskTitle == "" {
		taskTitle = "任务"
	}
	operator := strings.TrimSpace(input.OperatorName)
	if operator == "" {
		operator = "有人"
	}
	taskLink := taskTitle
	if input.OpenURL != "" {
		taskLink = fmt.Sprintf("[%s](%s)", taskTitle, input.OpenURL)
	}
	source := "GateCodrive"
	if no := strings.TrimSpace(input.RequirementNo); no != "" {
		source += " · #" + no
	}
	due := "未排期"
	if input.PlannedEndAt != nil && !input.PlannedEndAt.IsZero() {
		loc := time.FixedZone("Asia/Shanghai", shanghaiOffset)
		due = input.PlannedEndAt.In(loc).Format("2006-01-02")
		if days := overdueDays(*input.PlannedEndAt, input.Now); days > 0 {
			due = fmt.Sprintf("%s <font color='red'>（已逾期 %d 天）</font>", due, days)
		}
	}
	requirementTitle := strings.TrimSpace(input.RequirementTitle)
	if requirementTitle == "" {
		requirementTitle = "—"
	}
	elements := []any{
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": source}},
		map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": fmt.Sprintf("%s 催你尽快完成任务「%s」", operator, taskLink)}},
		map[string]any{"tag": "div", "fields": []any{
			map[string]any{"is_short": false, "text": map[string]any{"tag": "lark_md", "content": "**所属需求：**" + requirementTitle}},
			map[string]any{"is_short": false, "text": map[string]any{"tag": "lark_md", "content": "**计划完成：**" + due}},
		}},
	}
	if input.CompleteURL != "" {
		elements = append(elements, map[string]any{"tag": "action", "actions": []any{
			map[string]any{
				"tag":  "button",
				"type": "primary",
				"text": map[string]any{"tag": "plain_text", "content": "完成任务"},
				"url":  input.CompleteURL,
			},
		}})
	}
	card := map[string]any{
		"config": map[string]any{"wide_screen_mode": true},
		"header": map[string]any{
			"template": "orange",
			"title":    map[string]any{"tag": "plain_text", "content": "🔔 任务催办"},
		},
		"elements": elements,
	}
	raw, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
