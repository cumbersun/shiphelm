package larkopenapi

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const StakeholderTableRow = "【责任表】"

// Lark exports tables as HTML inside Markdown. Keep prose and non-responsibility
// tables verbatim. Replace a responsibility table only if its grid is understood.
func stakeholderTableText(markdown string) string {
	if !strings.Contains(strings.ToLower(markdown), "<table") {
		return markdown
	}
	z := html.NewTokenizer(strings.NewReader(markdown))
	var out strings.Builder
	start, offset, depth, copied := 0, 0, 0, 0
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		pos := offset
		offset += len(z.Raw())
		if kind != html.StartTagToken && kind != html.EndTagToken {
			continue
		}
		tag, _ := z.TagName()
		if string(tag) != "table" {
			continue
		}
		if kind == html.StartTagToken {
			if depth == 0 {
				start = pos
			}
			depth++
		} else if depth > 0 {
			depth--
			if depth == 0 {
				if rows := responsibilityRows(markdown[start:offset]); rows != "" {
					out.WriteString(markdown[copied:start])
					out.WriteByte('\n')
					out.WriteString(rows)
					copied = offset
				}
			}
		}
	}
	out.WriteString(markdown[copied:])
	return out.String()
}

func responsibilityRows(table string) string {
	if strings.Count(strings.ToLower(table), "<table") != 1 {
		return ""
	}
	root, err := html.Parse(strings.NewReader(table))
	if err != nil {
		return ""
	}
	var rows []*html.Node
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			rows = append(rows, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	if len(rows) < 2 {
		return ""
	}
	type span struct {
		value string
		until int
	}
	active := map[int]span{}
	var headers []string
	var out strings.Builder
	for i, row := range rows {
		var values []string
		fillSpans := func() {
			for {
				s, ok := active[len(values)]
				if !ok || s.until <= i {
					return
				}
				values = append(values, s.value)
			}
		}
		for c := row.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || (c.Data != "td" && c.Data != "th") {
				continue
			}
			fillSpans()
			rowSpan, colSpan := 1, 1
			for _, attr := range c.Attr {
				switch attr.Key {
				case "colspan":
					colSpan, err = strconv.Atoi(attr.Val)
					if err != nil || colSpan < 1 || (colSpan > 1 && (i == 0 || colSpan > len(headers)-len(values))) {
						return ""
					}
				case "rowspan":
					rowSpan, err = strconv.Atoi(attr.Val)
					if err != nil || rowSpan < 1 || rowSpan > len(rows)-i {
						return ""
					}
				}
			}
			var words []string
			var collect func(*html.Node)
			collect = func(n *html.Node) {
				if n.Type == html.TextNode {
					words = append(words, n.Data)
				}
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					collect(child)
				}
			}
			collect(c)
			value := strings.Join(strings.Fields(strings.Join(words, " ")), " ")
			value = strings.ReplaceAll(value, "｜", "|")
			for col := 0; col < colSpan; col++ {
				if active[len(values)].until > i {
					return ""
				}
				if rowSpan > 1 {
					active[len(values)] = span{value, i + rowSpan}
				}
				values = append(values, value)
				// A horizontal merge labels only its first column.
				value = ""
			}
		}
		fillSpans()
		if i == 0 {
			headers = values
			hasBusiness := false
			for k, h := range headers {
				headers[k] = strings.Trim(h, "* ")
				if headers[k] == "业务线" {
					hasBusiness = true
				}
			}
			if !hasBusiness {
				return ""
			}
			continue
		}
		if len(values) != len(headers) {
			return ""
		}
		out.WriteString(StakeholderTableRow)
		for k, v := range values {
			if k > 0 {
				out.WriteString("｜")
			}
			// Bound expansion from very long headers or vertically merged cells.
			if out.Len()+len(headers[k])+len(v) > 2<<20 {
				return ""
			}
			out.WriteString(headers[k])
			out.WriteString("：")
			out.WriteString(v)
		}
		out.WriteByte('\n')
	}
	return out.String()
}
