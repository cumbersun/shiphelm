package logic

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Stop at each table; tables inside cells are cell content, not card siblings.
func collabTables(root *html.Node) []*html.Node {
	var tables []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Data {
		case "table":
			tables = append(tables, n)
			return
		case "head", "script", "style", "template", "iframe", "object", "at", "pre", "code":
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				walk(c)
			}
		}
	}
	walk(root)
	return tables
}

// Remove the prefix ending immediately before table from its document. Each
// ancestor is split so surrounding lists, quotes and inline styles can render.
func collabBeforeTable(table *html.Node) *html.Node {
	var prefix *html.Node
	for n := table; n.Parent != nil; n = n.Parent {
		parent := n.Parent
		part := &html.Node{Type: parent.Type, Data: parent.Data, Attr: parent.Attr}
		for parent.FirstChild != n {
			child := parent.FirstChild
			parent.RemoveChild(child)
			part.AppendChild(child)
		}
		if prefix != nil {
			part.AppendChild(prefix)
		}
		prefix = part
	}
	table.Parent.RemoveChild(table)
	return prefix
}

func collabCellText(cell *html.Node) string {
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			return
		}
		switch n.Data {
		case "style", "script", "head", "img", "at", "iframe", "object", "template":
			return
		case "br":
			text.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Data == "p" || n.Data == "div" {
			text.WriteByte('\n')
		}
	}
	walk(cell)
	return strings.TrimSpace(collabExternalURL.ReplaceAllString(text.String(), ""))
}

// A native card table has no merged cells. Reserve their covered positions
// so the following values stay under their original column headers.
func collabCellSpan(cell *html.Node, attr string) int {
	span, _ := strconv.Atoi(collabAttr(cell, attr))
	return max(1, span)
}

func collabNativeTable(table *html.Node) (map[string]any, int) {
	var columns []map[string]string
	rows := []map[string]string{}
	cost := 0
	first := true
	// Look only at rows directly inside the table or its row groups.
	for group := table.FirstChild; group != nil; group = group.NextSibling {
		if group.Data != "thead" && group.Data != "tbody" && group.Data != "tfoot" {
			continue
		}
		occupiedUntil := [50]int{}
		rowNumber := 0
		for tr := group.FirstChild; tr != nil; tr = tr.NextSibling {
			if tr.Type != html.ElementNode || tr.Data != "tr" {
				continue
			}
			rowNumber++
			row := map[string]string{}
			isHeader := first
			i := 0
			for cell := tr.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type != html.ElementNode || (cell.Data != "td" && cell.Data != "th") {
					continue
				}
				for i < len(occupiedUntil) && occupiedUntil[i] >= rowNumber {
					i++
				}
				span := collabCellSpan(cell, "colspan")
				if span > len(occupiedUntil)-i {
					return nil, 0
				}
				key := "c" + strconv.Itoa(i+1)
				for len(columns) < i+span {
					columns = append(columns, map[string]string{"name": "c" + strconv.Itoa(len(columns)+1), "data_type": "text"})
				}
				rowspan := min(collabCellSpan(cell, "rowspan"), 65534)
				if collabAttr(cell, "rowspan") == "0" {
					rowspan = 65535
				} // Through the rest of this row group.
				for j := i; j < i+span; j++ {
					occupiedUntil[j] = rowNumber + rowspan - 1
				}
				text := collabCellText(cell)
				row[key] = text
				cost += 1 + utf8.RuneCountInString(text)
				isHeader = isHeader && cell.Data == "th"
				i += span
			}
			if i == 0 {
				continue
			}
			if isHeader {
				for _, col := range columns {
					col["display_name"] = row[col["name"]]
				}
			} else {
				rows = append(rows, row)
			}
			first = false
		}
	}
	if len(columns) == 0 {
		return nil, 0
	}
	if len(columns) > 3 {
		for _, col := range columns {
			col["width"] = "120px"
		}
	}
	return map[string]any{"tag": "table", "columns": columns, "rows": rows}, cost
}
