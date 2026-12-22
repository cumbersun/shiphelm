package larknotify

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const (
	commentCardTableMaxColumns    = 6
	commentCardTableMaxRows       = 8
	commentCardTableMaxBlocks     = 2
	commentCardTableCellMaxRunes  = 80
	commentCardTableTitleMaxRunes = 24
)

var activityTableSeparatorCellPattern = regexp.MustCompile(`^:?-{3,}:?$`)

type activityCardTable struct {
	headers []string
	rows    [][]string
}

func buildCommentContentElements(raw string, maxRunes int) []json.RawMessage {
	if strings.TrimSpace(raw) == "" {
		return []json.RawMessage{buildMarkdownDivElement("（无文字内容）")}
	}

	if maxRunes <= 0 {
		maxRunes = commentContentPreviewMaxLen
	}

	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	remaining := maxRunes
	tableCount := 0
	buffer := make([]string, 0, len(lines))
	elements := make([]json.RawMessage, 0, 4)

	flushText := func() {
		if len(buffer) == 0 || remaining <= 0 {
			buffer = buffer[:0]
			return
		}
		text := strings.TrimSpace(strings.Join(buffer, "\n"))
		buffer = buffer[:0]
		if text == "" {
			return
		}
		preview := activityMarkdownPreview(text, remaining)
		if preview == "" || preview == "（无文字内容）" {
			return
		}
		elements = append(elements, buildMarkdownDivElement(preview))
		remaining -= len([]rune(preview))
		if remaining < 0 {
			remaining = 0
		}
	}

	for i := 0; i < len(lines) && remaining > 0; {
		table, next, ok := parseActivityCardTable(lines, i)
		if ok && table != nil && tableCount < commentCardTableMaxBlocks {
			flushText()
			elements = append(elements, mustJSON(table.cardElement()))
			tableCount++
			remaining -= table.estimatedRunes()
			if remaining < 0 {
				remaining = 0
			}
			i = next
			continue
		}
		buffer = append(buffer, lines[i])
		i++
	}
	flushText()

	if len(elements) == 0 {
		return []json.RawMessage{buildMarkdownDivElement(activityMarkdownPreview(raw, maxRunes))}
	}
	return elements
}

func buildMarkdownDivElement(content string) json.RawMessage {
	return mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": content,
			"tag":     "lark_md",
		},
	})
}

func parseActivityCardTable(lines []string, start int) (*activityCardTable, int, bool) {
	if start < 0 || start >= len(lines) {
		return nil, start, false
	}
	header, ok := parseActivityTableRow(lines[start])
	if !ok {
		return nil, start, false
	}

	if start+1 < len(lines) && activityIsTableSeparatorLine(lines[start+1], len(header)) {
		rows := make([][]string, 0, 4)
		next := start + 2
		for next < len(lines) {
			if activityIsTableSeparatorLine(lines[next], len(header)) {
				next++
				continue
			}
			row, ok := parseActivityTableRow(lines[next])
			if !ok {
				break
			}
			rows = append(rows, row)
			next++
		}
		table := newActivityCardTable(header, rows)
		if table == nil {
			return nil, start, false
		}
		return table, next, true
	}

	rows := make([][]string, 0, 4)
	next := start + 1
	for next < len(lines) {
		if activityIsTableSeparatorLine(lines[next], len(header)) {
			next++
			continue
		}
		row, ok := parseActivityTableRow(lines[next])
		if !ok {
			break
		}
		rows = append(rows, row)
		next++
	}
	if len(rows) == 0 {
		return nil, start, false
	}
	table := newActivityCardTable(header, rows)
	if table == nil {
		return nil, start, false
	}
	return table, next, true
}

func parseActivityTableRow(line string) ([]string, bool) {
	row := strings.TrimSpace(line)
	if row == "" || !strings.Contains(row, "|") {
		return nil, false
	}
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	parts := strings.Split(row, "|")
	if len(parts) < 2 {
		return nil, false
	}
	cells := make([]string, 0, len(parts))
	hasContent := false
	for _, part := range parts {
		cell := strings.TrimSpace(part)
		if cell != "" {
			hasContent = true
		}
		cells = append(cells, cell)
	}
	if !hasContent {
		return nil, false
	}
	return cells, true
}

func activityIsTableSeparatorLine(line string, expectedCols int) bool {
	row := strings.TrimSpace(line)
	if row == "" || !strings.Contains(row, "|") {
		return false
	}
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	parts := strings.Split(row, "|")
	if len(parts) < 2 {
		return false
	}
	if expectedCols > 0 && len(parts) != expectedCols {
		return false
	}
	for _, part := range parts {
		if !activityTableSeparatorCellPattern.MatchString(strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

func newActivityCardTable(rawHeaders []string, rawRows [][]string) *activityCardTable {
	if len(rawHeaders) < 2 || len(rawRows) == 0 {
		return nil
	}
	columnCount := len(rawHeaders)
	if columnCount > commentCardTableMaxColumns {
		columnCount = commentCardTableMaxColumns
	}
	headers := make([]string, 0, columnCount)
	for idx := 0; idx < columnCount; idx++ {
		header := activityTableCellPreview(rawHeaders[idx], commentCardTableTitleMaxRunes)
		if header == "" {
			header = fmt.Sprintf("列%d", idx+1)
		}
		headers = append(headers, header)
	}

	rows := make([][]string, 0, minInt(len(rawRows), commentCardTableMaxRows))
	for _, raw := range rawRows {
		row := make([]string, 0, columnCount)
		nonEmpty := false
		for idx := 0; idx < columnCount; idx++ {
			cell := ""
			if idx < len(raw) {
				cell = activityTableCellPreview(raw[idx], commentCardTableCellMaxRunes)
			}
			if cell != "" {
				nonEmpty = true
			}
			row = append(row, cell)
		}
		if nonEmpty {
			rows = append(rows, row)
		}
		if len(rows) >= commentCardTableMaxRows {
			break
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return &activityCardTable{headers: headers, rows: rows}
}

func (t *activityCardTable) cardElement() map[string]interface{} {
	columns := make([]map[string]interface{}, 0, len(t.headers))
	for idx, header := range t.headers {
		columns = append(columns, map[string]interface{}{
			"name":         fmt.Sprintf("c%d", idx+1),
			"display_name": header,
			"data_type":    "text",
			"width":        "auto",
		})
	}
	rows := make([]map[string]interface{}, 0, len(t.rows))
	for _, row := range t.rows {
		entry := make(map[string]interface{}, len(t.headers))
		for idx := range t.headers {
			value := ""
			if idx < len(row) {
				value = row[idx]
			}
			entry[fmt.Sprintf("c%d", idx+1)] = value
		}
		rows = append(rows, entry)
	}
	pageSize := len(rows)
	if pageSize <= 0 {
		pageSize = 1
	}
	if pageSize > 10 {
		pageSize = 10
	}
	return map[string]interface{}{
		"tag":        "table",
		"row_height": "low",
		"page_size":  pageSize,
		"columns":    columns,
		"rows":       rows,
	}
}

func (t *activityCardTable) estimatedRunes() int {
	total := 0
	for _, header := range t.headers {
		total += len([]rune(header))
	}
	for _, row := range t.rows {
		for _, cell := range row {
			total += len([]rune(cell))
		}
	}
	if total == 0 {
		return 1
	}
	return total
}

func activityTableCellPreview(value string, maxRunes int) string {
	preview := activityMarkdownPreview(value, maxRunes)
	if preview == "（无文字内容）" {
		return ""
	}
	preview = strings.ReplaceAll(preview, "\n", " ")
	return strings.TrimSpace(preview)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
