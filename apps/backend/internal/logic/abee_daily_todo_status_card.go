package logic

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"
)

const abeeDailyTodoStatusCardLimit = 20

// appendAbeeDailyTodoStatusCard adds deterministic, checked task facts after
// the summary agent has finished. Untrusted task titles are never parsed as
// Markdown instructions or used to authorize a link.
func appendAbeeDailyTodoStatusCard(existing []byte, jobDate time.Time, chatID string,
	changed []AbeeTodoStatusFact,
) ([]byte, error) {
	if len(changed) == 0 || len(changed) > abeeDailyTodoStatusCardLimit || jobDate.IsZero() || strings.TrimSpace(chatID) == "" {
		return nil, fmt.Errorf("Abee daily TODO status card requires bounded changes and job scope")
	}
	var card abeeDailyCard
	if len(existing) > 0 {
		if err := json.Unmarshal(existing, &card); err != nil || len(card.Elements) < 2 {
			return nil, fmt.Errorf("Abee daily card cannot accept TODO status section")
		}
		card.Elements[len(card.Elements)-1].Text.Content = "*群聊摘要以原消息为准；TODO 状态以所标 Lark 回读或本地取消记录及核实时刻为准。*"
	} else {
		card.Config.WideScreenMode = true
		card.Header.Title.Tag = "plain_text"
		card.Header.Title.Content = "讨论总结 · " + jobDate.In(abeeDailyZone).Format("01-02") + " · 任务状态"
		card.Header.Template = "blue"
		var footer abeeDailyCardElement
		footer.Tag, footer.Text.Tag, footer.Text.Content = "div", "lark_md", "*任务状态来自 Lark 回读或本地取消记录；查询失败会标为未核实。*"
		card.Elements = []abeeDailyCardElement{footer}
	}
	lines := []string{"**本群 TODO 状态变化**"}
	for _, fact := range changed {
		if fact.ItemID == "" || fact.CheckedAt.IsZero() {
			return nil, fmt.Errorf("Abee daily TODO status fact lacks identity or check time")
		}
		label, ok := abeeDailyTodoStatusLabel(fact.Status)
		if !ok {
			return nil, fmt.Errorf("Abee daily TODO status fact has unknown state")
		}
		title := safeAbeeDailyTodoStatusTitle(fact.Summary)
		if title == "" {
			title = "未命名事项"
		}
		body := label + "（截至 " + fact.CheckedAt.In(abeeDailyZone).Format("01-02 15:04") + "）"
		line := "- " + title + "：" + withAbeeDailyTodoAssignees(body, fact, nil)
		if link := safeAbeeDailyTodoSourceLink(fact.SourceURL); link != "" {
			line += " · [原消息](" + link + ")"
		}
		lines = append(lines, line)
	}
	content := strings.Join(lines, "\n")
	if len(content) > 12000 {
		return nil, fmt.Errorf("Abee daily TODO status card exceeds size budget")
	}
	var section abeeDailyCardElement
	section.Tag, section.Text.Tag, section.Text.Content = "div", "lark_md", content
	last := len(card.Elements) - 1
	card.Elements = append(card.Elements[:last], append([]abeeDailyCardElement{section}, card.Elements[last:]...)...)
	return json.Marshal(card)
}

// Identity comes from the exact task GET (or frozen queued assignment), never
// from matching a title. Lark resolves a known open_id even without a label.
func withAbeeDailyTodoAssignees(line string, fact AbeeTodoStatusFact, names map[string]string) string {
	line = renderAbeeDailyMentions(line, names)
	seen := map[string]bool{}
	owners := []string{}
	for _, id := range fact.AssigneeOpenIDs {
		if !strings.HasPrefix(id, "ou_") || len(id) <= 3 || !abeeDailySafeMentionID.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		if strings.Contains(line, `<at id="`+id+`">`) {
			continue
		}
		owners = append(owners, `<at id="`+id+`">`+html.EscapeString(names[id])+`</at>`)
	}
	if len(owners) == 0 {
		return line
	}
	prefix := ""
	for _, bullet := range []string{"· ", "- "} {
		if strings.HasPrefix(line, bullet) {
			prefix, line = bullet, strings.TrimPrefix(line, bullet)
			break
		}
	}
	return prefix + strings.Join(owners, " ") + " " + line
}

func abeeDailyTodoStatusLabel(status string) (string, bool) {
	switch status {
	case "todo":
		return "未完成（Lark 已核实）", true
	case "fulfilled":
		return "创建前已完成（未创建 Lark 任务）", true
	case "done":
		return "已完成（Lark 已核实）", true
	case "cancelled":
		return "已取消（本地记录）", true
	case "cancel_pending":
		return "取消处理中（远端删除未确认）", true
	case "queued":
		return "待创建（本地排队）", true
	case "unverified":
		return "未核实（不可推断完成状态）", true
	}
	return "", false
}

func safeAbeeDailyTodoStatusTitle(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 100 {
		runes = runes[:100]
	}
	value = string(runes)
	value = strings.NewReplacer("*", "＊", "_", "＿", "[", "［", "]", "］", "`", "｀", "~", "～", "\\", "＼").Replace(value)
	return html.EscapeString(value)
}

func safeAbeeDailyTodoSourceLink(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" || parsed.Port() != "" ||
		(parsed.Hostname() != "applink.feishu.cn" && parsed.Hostname() != "applink.larksuite.com") ||
		strings.ContainsAny(raw, "()<> \t\n\r") {
		return ""
	}
	return parsed.String()
}
