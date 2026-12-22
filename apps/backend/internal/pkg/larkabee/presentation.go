package larkabee

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
)

type replyBlock struct {
	text    string
	headers []string
	rows    [][]string
}

// Lark's Markdown rendering is not full GFM. Render tables explicitly, keeping
// all other text (including fenced code) in its original order.
func replyCard(text string) string {
	return replyCardWithMention(text, "")
}

// Do not interpret incomplete tables while text is still arriving. The separate
// status element stays visible even when the draft contains an unclosed fence.
func draftReplyCard(text string) string {
	if text == "" {
		text = "Abee 正在继续处理，请稍候…"
	}
	card, _ := json.Marshal(map[string]any{
		"schema": "2.0",
		"config": map[string]any{"update_multi": true},
		"body": map[string]any{"elements": []map[string]any{
			{"tag": "markdown", "content": text},
			{"tag": "markdown", "content": "生成中…"},
		}},
	})
	return string(card)
}

func replyCardWithMention(text, openID string) string {
	elements := make([]map[string]any, 0)
	tables := 0
	for _, block := range replyBlocks(text) {
		if len(block.headers) == 0 {
			if block.text != "" {
				elements = append(elements, map[string]any{"tag": "markdown", "content": block.text})
			}
			continue
		}
		if tables >= 5 || len(block.headers) > 50 {
			elements = append(elements, map[string]any{"tag": "markdown", "content": tableList(block)})
			continue
		}
		columns := make([]map[string]any, len(block.headers))
		for i, header := range block.headers {
			columns[i] = map[string]any{"name": fmt.Sprintf("c%d", i), "display_name": header, "data_type": "lark_md", "width": "auto"}
		}
		rows := make([]map[string]string, 0, len(block.rows))
		for _, cells := range block.rows {
			row := make(map[string]string, len(cells))
			for i, cell := range cells {
				row[fmt.Sprintf("c%d", i)] = cell
			}
			rows = append(rows, row)
		}
		elements = append(elements, map[string]any{"tag": "table", "columns": columns, "rows": rows, "page_size": 10, "row_height": "auto"})
		tables++
	}
	if openID != "" {
		// Keep the mention outside the answer's tables and possibly unclosed fences.
		elements = append(elements, map[string]any{"tag": "markdown", "content": `<at id="` + html.EscapeString(openID) + `"></at>`})
	}
	width := "default"
	if tables > 0 {
		width = "fill"
	}
	card, _ := json.Marshal(map[string]any{
		"schema": "2.0",
		"config": map[string]any{"update_multi": true, "width_mode": width},
		"body":   map[string]any{"elements": elements},
	})
	return string(card)
}

func fallbackPostWithMention(text, openID string) string {
	post, _ := json.Marshal(map[string]any{
		"zh_cn": map[string]any{"content": [][]map[string]string{
			{{"tag": "md", "text": fallbackMarkdown(text)}},
			{{"tag": "at", "user_id": openID}},
		}},
	})
	return string(post)
}

func fallbackMarkdown(text string) string {
	blocks := replyBlocks(text)
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if len(block.headers) > 0 {
			parts = append(parts, tableList(block))
		} else {
			parts = append(parts, block.text)
		}
	}
	return strings.Join(parts, "\n")
}

func tableList(block replyBlock) string {
	var lines []string
	for _, row := range block.rows {
		for i, cell := range row {
			prefix := "  "
			if i == 0 {
				prefix = "- "
			}
			lines = append(lines, prefix+"**"+block.headers[i]+"**："+cell)
		}
	}
	return strings.Join(lines, "\n")
}

func replyBlocks(text string) []replyBlock {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var blocks []replyBlock
	start := 0
	var fence byte
	fenceSize := 0
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if len(trimmed) > 0 && (trimmed[0] == '`' || trimmed[0] == '~') {
			n := 0
			for n < len(trimmed) && trimmed[n] == trimmed[0] {
				n++
			}
			if n >= 3 {
				if fence == 0 {
					fence = trimmed[0]
					fenceSize = n
				} else if fence == trimmed[0] && n >= fenceSize && strings.TrimSpace(trimmed[n:]) == "" {
					fence = 0
				}
				continue
			}
		}
		if fence != 0 || i+2 >= len(lines) || strings.HasPrefix(lines[i], "    ") || strings.HasPrefix(lines[i], "\t") {
			continue
		}
		if !strings.Contains(lines[i], "|") || !strings.Contains(lines[i+1], "|") {
			continue
		}
		headers := tableCells(lines[i])
		separators := tableCells(lines[i+1])
		if len(headers) != len(separators) {
			continue
		}
		valid := true
		for _, cell := range separators {
			cell = strings.Trim(cell, ":")
			if len(cell) < 3 || strings.Trim(cell, "-") != "" {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		var rows [][]string
		end := i + 2
		for end < len(lines) && strings.Contains(lines[end], "|") {
			cells := tableCells(lines[end])
			if len(cells) != len(headers) {
				break
			}
			rows = append(rows, cells)
			end++
		}
		if len(rows) == 0 {
			continue
		} // Leave incomplete/ambiguous Markdown untouched.
		if start < i {
			blocks = append(blocks, replyBlock{text: strings.Join(lines[start:i], "\n")})
		}
		blocks = append(blocks, replyBlock{headers: headers, rows: rows})
		start = end
		i = end - 1
	}
	if start < len(lines) {
		blocks = append(blocks, replyBlock{text: strings.Join(lines[start:], "\n")})
	}
	return blocks
}

func tableCells(line string) []string {
	line = strings.TrimSpace(line)
	var cells []string
	var cell strings.Builder
	codeTicks := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if i+1 < len(line) {
				if line[i+1] != '|' {
					cell.WriteByte('\\')
				}
				i++
				cell.WriteByte(line[i])
			} else {
				cell.WriteByte(line[i])
			}
		case '`':
			n := 1
			for i+n < len(line) && line[i+n] == '`' {
				n++
			}
			if codeTicks == 0 {
				codeTicks = n
			} else if codeTicks == n {
				codeTicks = 0
			}
			cell.WriteString(line[i : i+n])
			i += n - 1
		case '|':
			if codeTicks != 0 {
				cell.WriteByte('|')
			} else {
				cells = append(cells, strings.TrimSpace(cell.String()))
				cell.Reset()
			}
		default:
			cell.WriteByte(line[i])
		}
	}
	cells = append(cells, strings.TrimSpace(cell.String()))
	if len(cells) > 1 && cells[0] == "" && strings.HasPrefix(line, "|") {
		cells = cells[1:]
	}
	if len(cells) > 1 && cells[len(cells)-1] == "" && strings.HasSuffix(line, "|") {
		cells = cells[:len(cells)-1]
	}
	return cells
}
