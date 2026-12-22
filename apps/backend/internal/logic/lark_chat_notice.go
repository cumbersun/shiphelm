package logic

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 群内的绑定 / 解绑提醒（对齐 Meegle 的「同步群绑定提醒」）：
//
//	同步群绑定提醒
//	Codriver · 需求 · {REQ-3031}
//	[需求标题](链接) 已与此群绑定
//
// 解绑同样带上标题与链接，只是末尾换成「已与此群解绑」。

const (
	larkChatNoticeBindTitle   = "同步群绑定提醒"
	larkChatNoticeUnbindTitle = "同步群解绑提醒"
	// 第一段固定产品名，不用空间名
	larkChatNoticeProduct = "Codriver"
)

// larkChatNoticeCard 构造飞书交互卡片内容。targetURL 为空时标题不做超链接。
func larkChatNoticeCard(objectType string, object larkChatObject, targetURL string, bound bool) string {
	title := larkChatNoticeUnbindTitle
	if bound {
		title = larkChatNoticeBindTitle
	}

	lines := make([]string, 0, 2)
	if meta := larkChatNoticeMetaLine(objectType, object); meta != "" {
		lines = append(lines, meta)
	}

	name := strings.TrimSpace(object.Title)
	if name == "" {
		name = larkChatObjectLabel(objectType)
	}
	if strings.TrimSpace(targetURL) != "" {
		name = fmt.Sprintf("[%s](%s)", name, strings.TrimSpace(targetURL))
	}
	if bound {
		lines = append(lines, name+" 已与此群绑定")
	} else {
		lines = append(lines, name+" 已与此群解绑")
	}

	body, _ := json.Marshal(map[string]any{
		"header": map[string]any{
			"title":    map[string]string{"tag": "plain_text", "content": title},
			"template": "blue",
		},
		"elements": []any{
			map[string]any{
				"tag":  "div",
				"text": map[string]string{"tag": "lark_md", "content": strings.Join(lines, "\n")},
			},
		},
	})
	return string(body)
}

// larkChatNoticeMetaLine 「Codriver · 需求 · {编号}」，编号缺失时跳过那一段。
func larkChatNoticeMetaLine(objectType string, object larkChatObject) string {
	parts := make([]string, 0, 3)
	parts = append(parts, larkChatNoticeProduct, larkChatObjectLabel(objectType))
	if code := strings.TrimSpace(object.Code); code != "" {
		parts = append(parts, code)
	}
	return strings.Join(parts, " · ")
}

func larkChatObjectLabel(objectType string) string {
	if objectType == larkChatObjectRequirement {
		return "需求"
	}
	return "项目"
}
