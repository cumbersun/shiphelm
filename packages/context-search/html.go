package contextsearch

import (
	"html"
	"strings"

	nethtml "golang.org/x/net/html"
)

// HTMLText extracts visible text for indexing and evidence rendering. It is
// not an HTML sanitizer and its output must never be treated as markup.
func HTMLText(source string) string {
	tokenizer := nethtml.NewTokenizer(strings.NewReader(source))
	parts := make([]string, 0)
	skipDepth := 0
	for {
		switch tokenizer.Next() {
		case nethtml.ErrorToken:
			return strings.Join(parts, " ")
		case nethtml.StartTagToken:
			name, _ := tokenizer.TagName()
			if skipDepth > 0 || isSkippedHTMLTag(string(name)) {
				skipDepth++
			}
		case nethtml.EndTagToken:
			if skipDepth > 0 {
				skipDepth--
			}
		case nethtml.TextToken:
			if skipDepth != 0 {
				continue
			}
			text := strings.TrimSpace(html.UnescapeString(string(tokenizer.Text())))
			if text != "" {
				parts = append(parts, text)
			}
		}
	}
}

func isSkippedHTMLTag(name string) bool {
	switch strings.ToLower(name) {
	case "script", "style", "template", "noscript":
		return true
	default:
		return false
	}
}
