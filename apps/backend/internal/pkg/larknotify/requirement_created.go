package larknotify

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"strings"
)

// Creation has its own card; status updates retain their existing template.
func buildRequirementCreatedCard(cfg *config.Config, p LifecyclePush, requirementID string) map[string]interface{} {
	link := RequirementBoardURL(cfg, requirementID)
	title := strings.NewReplacer("[", "\\[", "]", "\\]", "\n", " ").Replace(p.RequirementTitle)
	headline := title + " 创建成功"
	if link != "" {
		headline = fmt.Sprintf("[%s](%s) 创建成功", title, link)
	}
	elements := []interface{}{map[string]interface{}{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": headline}}}
	for _, line := range p.ExtraLines {
		elements = append(elements, map[string]interface{}{"tag": "div", "text": map[string]string{"tag": "plain_text", "content": line}})
	}
	if link != "" {
		elements = append(elements, map[string]interface{}{"tag": "action", "actions": []interface{}{map[string]interface{}{"tag": "button", "type": "primary", "text": map[string]string{"tag": "plain_text", "content": "查看详情"}, "url": link}}})
	}
	return map[string]interface{}{"config": map[string]bool{"wide_screen_mode": true}, "header": map[string]interface{}{"template": "blue", "title": map[string]string{"tag": "plain_text", "content": "🆕 需求创建成功"}}, "elements": elements}
}
