package larkabee

import (
	"regexp"
	"strings"
)

var codriveURL = regexp.MustCompile(`https://[^\s<>()]+`)
var objectLabel = regexp.MustCompile(`(?:^|[•*-]\s*)([A-Z]+-\d+[^：:\n]{0,60})[：:]\s*$`)

// compactCodriveLinks turns bare links to this environment's Codrive site into
// Markdown anchors before the final Lark card and its fallback are rendered.
// Existing anchors, external links and fenced code are left alone.
func compactCodriveLinks(reply, baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return reply
	}
	lines := strings.Split(reply, "\n")
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		matches := codriveURL.FindAllStringIndex(line, -1)
		for j := len(matches) - 1; j >= 0; j-- {
			start, end := matches[j][0], matches[j][1]
			url := strings.TrimRight(line[start:end], ",，。；;")
			end = start + len(url)
			if !strings.HasPrefix(url, base+"/") || strings.HasSuffix(line[:start], "](") || strings.HasSuffix(line[:start], "<") {
				continue
			}
			prefix := line[:start]
			if label := objectLabel.FindStringSubmatchIndex(prefix); label != nil {
				name := strings.TrimSpace(prefix[label[2]:label[3]])
				line = prefix[:label[2]] + "[" + escapeMarkdownText(name) + "](" + escapeMarkdownURL(url) + ")" + line[end:]
			} else {
				line = prefix + "[查看 Codrive 页面](" + escapeMarkdownURL(url) + ")" + line[end:]
			}
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
