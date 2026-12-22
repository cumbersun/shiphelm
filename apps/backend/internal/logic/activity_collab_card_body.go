package logic

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"golang.org/x/net/html"
)

var (
	collabMarkdownParser = goldmark.New(goldmark.WithExtensions(extension.TaskList, extension.Table))
	collabExternalURL    = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s<>]+`)
	collabCodeLanguage   = regexp.MustCompile(`^[a-zA-Z0-9_+#-]{1,32}$`)
	// Card Markdown supports HTML entities for literal punctuation. Only the
	// renderer emits formatting. User links and native <at> tags stay inert.
	collabLiteral = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "&#92;",
		"[", "&#91;", "]", "&#93;", "*", "&#42;", "_", "&#95;", "~", "&#126;", "`", "&#96;", "|", "&#124;")
)

func collabMarkdownElement(text string) map[string]any {
	return map[string]any{"tag": "markdown", "content": text}
}

func collabCommentBody(content activityContentDocument) []map[string]any {
	raw := content.Raw
	if content.Format == types.ActivityContentFormatMarkdown {
		var buf bytes.Buffer
		if err := collabMarkdownParser.Convert([]byte(raw), &buf); err != nil {
			return []map[string]any{collabMarkdownElement("详情见 Codrive")}
		}
		raw = buf.String()
	}
	root, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return []map[string]any{collabMarkdownElement("详情见 Codrive")}
	}
	// Strip user URLs before measuring prefixes, so even a truncated URL stays private.
	for n := range root.Descendants() {
		if n.Type == html.TextNode {
			n.Data = collabExternalURL.ReplaceAllString(n.Data, "")
		}
	}
	var elements []map[string]any
	remaining := 3000
	appendText := func(node *html.Node) bool {
		body := renderCollabBody(node)
		if body == "" {
			return true
		}
		if remaining == 0 {
			return false
		}
		fits := utf8.RuneCountInString(body) <= remaining
		if !fits {
			body = collabLimitedMarkdown(node, remaining)
		}
		elements = append(elements, collabMarkdownElement(body))
		remaining -= utf8.RuneCountInString(body)
		return fits
	}
	// Each native table must be a root-level card element. Split the visible
	// document there, retaining the original markup around each text fragment.
	nativeTables := 0
	for _, table := range collabTables(root) {
		// Leave an in-place reference for tables exceeding Lark's five-table or
		// fifty-column limits; following paragraphs still belong to the card.
		element, cost := collabNativeTable(table)
		if nativeTables == 5 || element == nil {
			hint := &html.Node{Type: html.ElementNode, Data: "p"}
			hint.AppendChild(&html.Node{Type: html.TextNode, Data: "表格详情见 Codrive"})
			table.Parent.InsertBefore(hint, table)
			table.Parent.RemoveChild(table)
			continue
		}
		if !appendText(collabBeforeTable(table)) {
			return elements
		}
		if cost > remaining {
			if remaining > 0 {
				elements = append(elements, collabMarkdownElement("…"))
			}
			return elements
		}
		nativeTables++
		elements = append(elements, element)
		remaining -= cost
	}
	appendText(root)
	if len(elements) == 0 {
		return []map[string]any{collabMarkdownElement("详情见 Codrive")}
	}
	return elements
}

func collabLimitedMarkdown(root *html.Node, limit int) string {
	// Render a prefix of the document so emphasis, code fences and nested lists
	// stay balanced even when a long comment must end in the middle of a block.
	size := 1
	for n := range root.Descendants() {
		size++
		if n.Type == html.TextNode {
			size += utf8.RuneCountInString(n.Data)
		}
	}
	best := ""
	for low, high := 1, size; low <= high; {
		mid := low + (high-low)/2
		remaining := mid
		candidate := renderCollabBody(collabPrefix(root, &remaining, false))
		if utf8.RuneCountInString(candidate)+2 <= limit {
			best = candidate
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return strings.TrimSpace(best + "\n…")
}

func renderCollabBody(root *html.Node) string {
	// Transparent inline spans can split one visible URL across text nodes.
	return strings.TrimSpace(collabExternalURL.ReplaceAllString(collabBlocks(root, "\n\n"), ""))
}

func collabPrefix(n *html.Node, remaining *int, inPre bool) *html.Node {
	*remaining -= 1
	prefix := &html.Node{Type: n.Type, Data: n.Data, Attr: n.Attr}
	if n.Type == html.TextNode {
		runes := []rune(n.Data)
		if len(runes) > *remaining {
			prefix.Data = string(runes[:*remaining])
			if inPre {
				prefix.Data = prefix.Data[:strings.LastIndexByte(prefix.Data, '\n')+1]
			}
			*remaining = 0
		} else {
			*remaining -= len(runes)
		}
	}
	for c := n.FirstChild; c != nil && *remaining > 0; c = c.NextSibling {
		prefix.AppendChild(collabPrefix(c, remaining, inPre || n.Data == "pre"))
	}
	return prefix
}

// Inline siblings share a paragraph. Between blocks, editorial whitespace is
// supplied here rather than copied from Goldmark's pretty-printed HTML.
func collabBlocks(parent *html.Node, separator string) string {
	var blocks []string
	var inline strings.Builder
	flush := func() {
		if text := strings.TrimSpace(inline.String()); text != "" {
			blocks = append(blocks, text)
		}
		inline.Reset()
	}
	for n := parent.FirstChild; n != nil; n = n.NextSibling {
		var block string
		if n.Type != html.ElementNode {
			inline.WriteString(collabInline(n))
			continue
		}
		switch n.Data {
		case "html", "body", "div", "p":
			block = collabBlocks(n, separator)
		case "ul", "ol":
			block = collabList(n)
		case "blockquote":
			if quote := collabBlocks(n, "\n\n"); quote != "" {
				block = "│ " + strings.ReplaceAll(quote, "\n", "\n│ ")
			}
		case "h1", "h2", "h3", "h4", "h5", "h6":
			block = collabWrap("**", collabBlocks(n, separator))
		case "pre":
			block = collabPre(n)
		default:
			inline.WriteString(collabInline(n))
			continue
		}
		flush()
		if block != "" {
			if parent.Data == "li" && len(blocks) == 0 && (n.Data == "ol" || n.Data == "ul" || n.Data == "pre") {
				blocks = append(blocks, "") // A list item may start directly with another block.
			}
			blocks = append(blocks, block)
		}
	}
	flush()
	return strings.Join(blocks, separator)
}

func collabList(list *html.Node) string {
	number := 1
	if start, err := strconv.Atoi(collabAttr(list, "start")); err == nil {
		number = start
	}
	var lines []string
	for item := list.FirstChild; item != nil; item = item.NextSibling {
		if item.Type != html.ElementNode || item.Data != "li" {
			continue
		}
		marker := "- "
		if list.Data == "ol" {
			marker = strconv.Itoa(number) + ". "
			number++
		}
		if text := collabBlocks(item, "\n"); text != "" {
			lines = append(lines, marker+strings.ReplaceAll(text, "\n", "\n    "))
		}
	}
	return strings.Join(lines, "\n")
}

func collabAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func collabWrap(marker, text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	return marker + text + marker
}

func collabInline(n *html.Node) string {
	if n.Type == html.TextNode {
		text := n.Data
		if prev := n.PrevSibling; prev != nil && prev.Type == html.ElementNode && prev.Data == "br" {
			text = strings.TrimPrefix(text, "\n")
		}
		return collabLiteral.Replace(text)
	}
	if n.Type != html.ElementNode {
		return ""
	}
	switch n.Data {
	case "script", "style", "head", "img", "at", "iframe", "object", "template":
		return ""
	case "code":
		return collabWrap("`", strings.ReplaceAll(collabCodeText(n), "`", "&#96;"))
	case "br":
		return "\n"
	case "input":
		if collabAttr(n, "type") == "checkbox" {
			for _, a := range n.Attr {
				if a.Key == "checked" {
					return "☑"
				}
			}
			return "☐"
		}
		return ""
	}
	var children strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		children.WriteString(collabInline(c))
	}
	text := children.String()
	switch n.Data {
	case "strong", "b":
		return collabWrap("**", text)
	case "em", "i":
		return collabWrap("*", text)
	default:
		return text // Links and mention spans contribute their visible label only.
	}
}

// Code spans and fences already protect emphasis characters such as "_" and "*".
func collabCodeText(parent *html.Node) string {
	var code strings.Builder
	for n := parent.FirstChild; n != nil; n = n.NextSibling {
		switch n.Type {
		case html.TextNode:
			code.WriteString(n.Data)
		case html.ElementNode:
			switch n.Data {
			case "code", "span":
				code.WriteString(collabCodeText(n))
			case "br":
				code.WriteByte('\n')
			}
		}
	}
	return code.String()
}

func collabPre(pre *html.Node) string {
	raw := strings.TrimSuffix(collabCodeText(pre), "\n")
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	language := ""
	if code := pre.FirstChild; code != nil && code.Type == html.ElementNode && code.Data == "code" {
		if lang, ok := strings.CutPrefix(collabAttr(code, "class"), "language-"); ok && collabCodeLanguage.MatchString(lang) {
			language = lang
		}
	}
	// Embedded fences are literal code and must not terminate our card block.
	raw = strings.ReplaceAll(raw, "```", "&#96;&#96;&#96;")
	return "```" + language + "\n" + raw + "\n```"
}
