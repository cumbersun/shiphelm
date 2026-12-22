package larknotify

import (
	"cmp"
	"regexp"
	"strings"
)

type FeedbackCardAssignee struct {
	Name       string
	LarkUserID string `json:",omitempty"`
}

type FeedbackCreationCard struct {
	FeedbackNo, Title, TypeLabel, StatusLabel, BusinessName, ClientTypes, Tags string
	TSNames, ReviewerNames, TSCheckNames, WatcherNames, DetailURL              string
	SiteLabel                                                                  string                            `json:",omitempty"`
	Assignees                                                                  map[string][]FeedbackCardAssignee `json:",omitempty"`
}

// Lark's lark_md uses HTML entities to display markup characters literally.
var feedbackCardTextEscaper = strings.NewReplacer(
	"&", "&amp;", "<", "&#60;", ">", "&#62;", "\"", "&#34;", "'", "&#39;",
	"[", "&#91;", "]", "&#93;", "(", "&#40;", ")", "&#41;", "\\", "&#92;",
	"*", "&#42;", "_", "&#95;", "~", "&sim;", "`", "&#96;", "!", "&#33;",
	"/", "&#47;", "#", "&#35;", ":", "&#58;", "$", "&#36;", "-", "&#45;", "+", "&#43;",
	"\r\n", " ", "\r", " ", "\n", " ",
)

var feedbackCardLarkUserID = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func feedbackCardAssigneeMarkdown(assignees []FeedbackCardAssignee, fallbackNames string) string {
	if len(assignees) == 0 {
		return feedbackCardTextEscaper.Replace(cmp.Or(fallbackNames, "未分配"))
	}
	people := make([]string, 0, len(assignees))
	for _, assignee := range assignees {
		id := strings.TrimSpace(assignee.LarkUserID)
		if feedbackCardLarkUserID.MatchString(id) && !strings.EqualFold(id, "all") {
			people = append(people, `<at id="`+id+`"></at>`)
		} else {
			people = append(people, feedbackCardTextEscaper.Replace(assignee.Name))
		}
	}
	return strings.Join(people, "、")
}

func BuildFeedbackCreationCard(p FeedbackCreationCard) map[string]any {
	metadata := "用户反馈单"
	if p.SiteLabel != "" {
		metadata = p.SiteLabel + " · " + metadata
	}
	if p.FeedbackNo != "" {
		metadata += " · #" + p.FeedbackNo
	}

	markdown := func(content string) map[string]any {
		return map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": content}}
	}
	detailURL := strings.TrimSpace(p.DetailURL)
	hasDetailURL := activityIsHTTPURL(detailURL)
	title := feedbackCardTextEscaper.Replace(p.Title)
	if hasDetailURL {
		linkTarget := strings.NewReplacer("(", "%28", ")", "%29").Replace(detailURL)
		title = "[" + title + "](" + linkTarget + ")"
	}

	reviewer := map[string]string{"问题": "QC", "建议": "PD"}[p.TypeLabel]
	status := feedbackCardTextEscaper.Replace(cmp.Or(p.StatusLabel, "待受理"))
	plain := func(value, fallback string) string {
		return feedbackCardTextEscaper.Replace(cmp.Or(value, fallback))
	}
	details := []string{
		"**用户反馈类型：** " + plain(p.TypeLabel, "未设置"),
		"**主导业务线：** " + plain(p.BusinessName, "未设置"),
		"**所属端：** " + plain(p.ClientTypes, "未设置"),
		"**TS：** " + feedbackCardAssigneeMarkdown(p.Assignees["TS"], p.TSNames),
		"**" + cmp.Or(reviewer, "PD/QC") + "：** " + feedbackCardAssigneeMarkdown(p.Assignees[reviewer], p.ReviewerNames),
		"**TS检查：** " + feedbackCardAssigneeMarkdown(p.Assignees["TSCHECK"], p.TSCheckNames),
		"**关注人：** " + feedbackCardAssigneeMarkdown(p.Assignees["WATCHER"], p.WatcherNames),
		"**反馈单打标：** " + plain(p.Tags, "未设置"),
	}
	elements := []any{
		markdown("**🔄 您有一条新的用户反馈，请及时处理**"),
		map[string]any{"tag": "note", "elements": []any{map[string]any{"tag": "plain_text", "content": metadata}}},
		markdown(title),
		markdown("**节点名称：** " + reviewer + "受理\n**状态：** " + status),
		markdown(strings.Join(details, "\n")),
	}
	if hasDetailURL {
		elements = append(elements, map[string]any{
			"tag": "action",
			"actions": []any{map[string]any{
				"tag":  "button",
				"type": "default",
				"text": map[string]any{"tag": "plain_text", "content": "查看详情"},
				"url":  detailURL,
			}},
		})
	}
	return map[string]any{
		"config":   map[string]any{"wide_screen_mode": true},
		"elements": elements,
	}
}
