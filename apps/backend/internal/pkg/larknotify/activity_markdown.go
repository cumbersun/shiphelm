package larknotify

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	activityMentionMarkdownPattern = regexp.MustCompile(`\[@([^\]]+)\]\(#activity-mention[^)]*\)`)
	activityImageMarkdownPattern   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	activityLinkMarkdownPattern    = regexp.MustCompile(`\[([^\]]+)\]\(((?:[^()\\]|\\.|\([^()]*\))+?)\)`)
	activityFencedCodePattern      = regexp.MustCompile("(?s)```\\s*([A-Za-z0-9_+-]*)\\n(.*?)```")
	activityInlineCodePattern      = regexp.MustCompile("`([^`\\n]+)`")
	activityHeadingLinePattern     = regexp.MustCompile(`(?m)^(\s{0,3})(#{1,6})\s+(.*)$`)
	activityQuotePattern           = regexp.MustCompile(`(?m)^\s*>\s?`)
	activityTaskDonePattern        = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[[xX]\]\s+`)
	activityTaskTodoPattern        = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[\s\]\s+`)
	activityUnorderedListPattern   = regexp.MustCompile(`(?m)^(\s*)[-*+]\s+`)
	activityOrderedListPattern     = regexp.MustCompile(`(?m)^(\s*)(\d+)\.\s+`)
	activityTableRowPattern        = regexp.MustCompile(`^\s*\|?.+\|.+\|?\s*$`)
	activityHorizontalRulePattern  = regexp.MustCompile(`(?m)^\s*([-*_]\s*){3,}$`)
	activityTableSeparatorPattern  = regexp.MustCompile(`(?m)^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)+\|?\s*$`)
	activitySummaryInlinePattern   = regexp.MustCompile(`(?is)<summary[^>]*>(.*?)</summary>`)
	activitySummaryOpenTagPattern  = regexp.MustCompile(`(?i)<summary[^>]*>`)
	activitySummaryCloseTagPattern = regexp.MustCompile(`(?i)</summary>`)
	activityDetailsOpenTagPattern  = regexp.MustCompile(`(?i)<details[^>]*>`)
	activityDetailsCloseTagPattern = regexp.MustCompile(`(?i)</details>`)
	activityHTMLTagPattern         = regexp.MustCompile(`</?[^>\n]+>`)
	activityControlRunesPattern    = regexp.MustCompile(`[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]`)
	activityMultiBlankPattern      = regexp.MustCompile(`\n{3,}`)
)

func activityMarkdownPreview(raw string, maxRunes int) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "（无文字内容）"
	}

	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = activityControlRunesPattern.ReplaceAllString(text, "")
	text = activityMentionMarkdownPattern.ReplaceAllString(text, "@$1")
	text = activityImageMarkdownPattern.ReplaceAllStringFunc(text, func(fragment string) string {
		parts := activityImageMarkdownPattern.FindStringSubmatch(fragment)
		if len(parts) != 3 {
			return fragment
		}
		alt := strings.TrimSpace(parts[1])
		if alt == "" {
			alt = "图片"
		}
		link := strings.TrimSpace(parts[2])
		if activityIsHTTPURL(link) {
			return fmt.Sprintf("[%s](%s)", alt, link)
		}
		return "🖼️ " + alt
	})
	text = activityLinkMarkdownPattern.ReplaceAllStringFunc(text, activityNormalizeMarkdownLink)
	text = activityFencedCodePattern.ReplaceAllStringFunc(text, activityDowngradeFencedCode)
	text = activityInlineCodePattern.ReplaceAllString(text, "$1")
	text = activityHeadingLinePattern.ReplaceAllStringFunc(text, activityNormalizeHeadingLine)
	text = activityQuotePattern.ReplaceAllString(text, "引用：")
	text = activityTaskDonePattern.ReplaceAllString(text, "☑ ")
	text = activityTaskTodoPattern.ReplaceAllString(text, "☐ ")
	text = activityUnorderedListPattern.ReplaceAllString(text, "$1• ")
	text = activityOrderedListPattern.ReplaceAllString(text, "$1$2. ")
	text = activityNormalizeTableBlocks(text)
	text = activityHorizontalRulePattern.ReplaceAllString(text, "——")
	text = activityTableSeparatorPattern.ReplaceAllString(text, "")
	text = activityNormalizeDetailsTags(text)
	text = activityHTMLTagPattern.ReplaceAllStringFunc(text, html.EscapeString)
	text = activityMultiBlankPattern.ReplaceAllString(text, "\n\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return "（无文字内容）"
	}

	if maxRunes <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "..."
}

func activityNormalizeMarkdownLink(fragment string) string {
	parts := activityLinkMarkdownPattern.FindStringSubmatch(fragment)
	if len(parts) != 3 {
		return fragment
	}
	label := strings.TrimSpace(parts[1])
	if label == "" {
		label = "链接"
	}
	target := strings.TrimSpace(parts[2])
	if idx := strings.IndexAny(target, " \t\n"); idx >= 0 {
		target = target[:idx]
	}
	target = strings.Trim(target, "<>")
	if activityIsHTTPURL(target) {
		return fmt.Sprintf("[%s](%s)", label, target)
	}
	return label + "（链接已省略）"
}

func activityDowngradeFencedCode(fragment string) string {
	parts := activityFencedCodePattern.FindStringSubmatch(fragment)
	if len(parts) != 3 {
		return fragment
	}
	language := strings.ToLower(strings.TrimSpace(parts[1]))
	body := strings.TrimSpace(parts[2])
	if body == "" {
		return ""
	}
	header := "【代码块】"
	if language != "" {
		header = "【代码块 " + language + "】"
	}
	return header + "\n" + body
}

func activityNormalizeHeadingLine(fragment string) string {
	parts := activityHeadingLinePattern.FindStringSubmatch(fragment)
	if len(parts) != 4 {
		return fragment
	}
	level := len(parts[2])
	title := strings.TrimSpace(parts[3])
	if title == "" {
		return ""
	}
	return fmt.Sprintf("%s【H%d】 %s", parts[1], level, title)
}

func activityNormalizeDetailsTags(text string) string {
	text = activitySummaryInlinePattern.ReplaceAllStringFunc(text, func(fragment string) string {
		parts := activitySummaryInlinePattern.FindStringSubmatch(fragment)
		if len(parts) != 2 {
			return "详情"
		}
		title := strings.TrimSpace(parts[1])
		if title == "" {
			return "详情"
		}
		return "详情：" + title
	})
	text = activitySummaryOpenTagPattern.ReplaceAllString(text, "详情：")
	text = activitySummaryCloseTagPattern.ReplaceAllString(text, "")
	text = activityDetailsOpenTagPattern.ReplaceAllString(text, "")
	text = activityDetailsCloseTagPattern.ReplaceAllString(text, "")
	return text
}

func activityNormalizeTableBlocks(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return text
	}
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		if activityIsMarkdownTableHeader(lines, i) {
			if row := activityNormalizeTableRow(lines[i]); row != "" {
				out = append(out, row)
			}
			i += 2 // skip header + separator
			for i < len(lines) && activityTableRowPattern.MatchString(lines[i]) {
				if row := activityNormalizeTableRow(lines[i]); row != "" {
					out = append(out, row)
				}
				i++
			}
			continue
		}
		if activityTableRowPattern.MatchString(lines[i]) {
			if row := activityNormalizeTableRow(lines[i]); row != "" {
				out = append(out, row)
				i++
				continue
			}
		}
		out = append(out, lines[i])
		i++
	}
	return strings.Join(out, "\n")
}

func activityIsMarkdownTableHeader(lines []string, index int) bool {
	if index < 0 || index+1 >= len(lines) {
		return false
	}
	return activityTableRowPattern.MatchString(lines[index]) && activityTableSeparatorPattern.MatchString(lines[index+1])
}

func activityNormalizeTableRow(raw string) string {
	row := strings.TrimSpace(raw)
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	if row == "" {
		return ""
	}
	parts := strings.Split(row, "|")
	cells := make([]string, 0, len(parts))
	for _, part := range parts {
		cell := strings.TrimSpace(part)
		if cell == "" {
			continue
		}
		cells = append(cells, cell)
	}
	if len(cells) == 0 {
		return ""
	}
	return strings.Join(cells, " ｜ ")
}

func activityIsHTTPURL(value string) bool {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	if u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}
