package caseimport

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// fieldLineRe 匹配「**键**: 值」字段行，允许列表短横前缀与全/半角冒号。
	fieldLineRe = regexp.MustCompile(`^\s*(?:[-*]\s+)?\*\*([^*]+)\*\*\s*[:：]\s*(.*)$`)
	// boldHeaderRe 匹配「**键**」独立加粗小节标题（无冒号无值），如「**测试步骤**」「**预期结果**」。
	boldHeaderRe = regexp.MustCompile(`^\s*(?:[-*]\s+)?\*\*([^*]+)\*\*\s*$`)
	// numItemRe 匹配「1. 条目」编号列表行。
	numItemRe = regexp.MustCompile(`^\s*\d+[.、]\s*(.*)$`)
	// tcHeadingRe 匹配「TC_xxx: 标题」用例标题文本。
	tcHeadingRe = regexp.MustCompile(`^(TC_\S+?)\s*[:：]\s*(.*)$`)
)

// splitLines 统一换行符后按行拆分。
func splitLines(input []byte) []string {
	return strings.Split(strings.ReplaceAll(string(input), "\r\n", "\n"), "\n")
}

// headingLevel 解析标题行，返回 # 级数（支持到 7 级方言）与标题文本；非标题行返回 0。
func headingLevel(line string) (int, string) {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n >= len(line) || line[n] != ' ' {
		return 0, ""
	}
	return n, strings.TrimSpace(line[n+1:])
}

// parseTCHeading 解析「TC_xxx: 标题」标题文本；非 TC 用例标题返回 ok=false。
func parseTCHeading(text string) (id, title string, ok bool) {
	if m := tcHeadingRe.FindStringSubmatch(text); m != nil {
		return m[1], strings.TrimSpace(m[2]), true
	}
	if strings.HasPrefix(text, "TC_") && !strings.ContainsAny(text, " \t") {
		return text, "", true
	}
	return "", "", false
}

// stripBracketPrefix 去掉标题的「[xxx] 」前缀，返回净标题与前缀内文本。
func stripBracketPrefix(title string) (clean, prefix string) {
	t := strings.TrimSpace(title)
	if strings.HasPrefix(t, "[") {
		if i := strings.Index(t, "]"); i > 0 {
			return strings.TrimSpace(t[i+1:]), strings.TrimSpace(t[1:i])
		}
	}
	return t, ""
}

// splitTitle 多前置拆分时第 2 条起追加全角序号后缀「（2）（3）…」。
func splitTitle(base string, idx int) string {
	if idx == 0 {
		return base
	}
	return fmt.Sprintf("%s（%d）", base, idx+1)
}

// caseBody 用例正文解析结果：字段行按出现序保留，步骤/预期节与表格行分开收集。
type caseBody struct {
	fields  [][2]string
	steps   []string
	expects []string
	table   []string
}

// parseCaseBody 解析用例正文行。stepKeys/expectKeys 指定进入步骤/预期节的字段键；
// 编号条目归入当前节，表格行原样收集，其余字段行记入 fields。
func parseCaseBody(lines []string, stepKeys, expectKeys map[string]bool) caseBody {
	var b caseBody
	const (
		secNone = iota
		secStep
		secExpect
	)
	sec := secNone
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "|") {
			b.table = append(b.table, t)
			continue
		}
		if m := fieldLineRe.FindStringSubmatch(line); m != nil {
			key := strings.TrimSpace(m[1])
			switch {
			case stepKeys[key]:
				sec = secStep
			case expectKeys[key]:
				sec = secExpect
			default:
				sec = secNone
				b.fields = append(b.fields, [2]string{key, strings.TrimSpace(m[2])})
			}
			continue
		}
		// 独立加粗小节标题（无冒号），如「**测试步骤**」「**预期结果**」：据键进入对应节；
		// 其它加粗标题结束当前节。否则步骤/预期以标题而非字段行引出的方言会被整节丢弃。
		if m := boldHeaderRe.FindStringSubmatch(line); m != nil {
			key := strings.TrimSpace(m[1])
			switch {
			case stepKeys[key]:
				sec = secStep
			case expectKeys[key]:
				sec = secExpect
			default:
				sec = secNone
			}
			continue
		}
		if m := numItemRe.FindStringSubmatch(line); m != nil {
			item := strings.TrimSpace(m[1])
			switch sec {
			case secStep:
				b.steps = append(b.steps, item)
			case secExpect:
				b.expects = append(b.expects, item)
			}
			continue
		}
		// 续行拼接到所在节的上一条目。
		switch sec {
		case secStep:
			if n := len(b.steps); n > 0 {
				b.steps[n-1] += "\n" + t
			}
		case secExpect:
			if n := len(b.expects); n > 0 {
				b.expects[n-1] += "\n" + t
			}
		}
	}
	return b
}

// splitTableRow 拆分表格行为各单元格文本。
func splitTableRow(row string) []string {
	t := strings.TrimSpace(row)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	cells := strings.Split(t, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// isSeparatorRow 判断是否为表头分隔行（仅含 - : 与空白）。
func isSeparatorRow(cells []string) bool {
	hasDash := false
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
		if strings.Contains(c, "-") {
			hasDash = true
		}
	}
	return hasDash
}

// parseStepTable 解析「| # | 操作 | 期望结果 | 步骤结果 |」形态的步骤表格；
// 「步骤结果」列忽略；首行找不到「操作/期望结果」列头时返回 ok=false。
func parseStepTable(rows []string) (steps []Step, ok bool) {
	if len(rows) == 0 {
		return nil, false
	}
	opIdx, expIdx := -1, -1
	for i, cell := range splitTableRow(rows[0]) {
		switch cell {
		case "操作":
			opIdx = i
		case "期望结果":
			expIdx = i
		}
	}
	if opIdx < 0 || expIdx < 0 {
		return nil, false
	}
	cellAt := func(cells []string, i int) string {
		if i < len(cells) {
			return cells[i]
		}
		return ""
	}
	for _, row := range rows[1:] {
		cells := splitTableRow(row)
		if isSeparatorRow(cells) {
			continue
		}
		steps = append(steps, Step{Step: cellAt(cells, opIdx), Expected: cellAt(cells, expIdx)})
	}
	return steps, true
}

// pairSteps 将步骤与预期按序号配对写入用例；数量不等时记告警并按较小数配对，
// 多出的步骤 Expected 留空，多出的预期丢弃。
func pairSteps(steps, expects []string, c *Case) {
	if len(steps) != len(expects) && (len(steps) > 0 || len(expects) > 0) {
		c.Warnings = append(c.Warnings,
			fmt.Sprintf("步骤数(%d)与预期数(%d)不一致，按较小数配对", len(steps), len(expects)))
	}
	for i, s := range steps {
		st := Step{Step: s}
		if i < len(expects) {
			st.Expected = expects[i]
		}
		c.Steps = append(c.Steps, st)
	}
}

// setCF 写入自定义字段，按需初始化 map。
func setCF(c *Case, key, val string) {
	if c.CustomFields == nil {
		c.CustomFields = map[string]string{}
	}
	c.CustomFields[key] = val
}

// finalizeCase 统一草稿判定：缺标题、缺步骤或任一步骤缺预期 → Incomplete。
func finalizeCase(c *Case) {
	if strings.TrimSpace(c.Title) == "" {
		c.Incomplete = true
		c.Warnings = append(c.Warnings, "缺少用例标题")
	}
	if len(c.Steps) == 0 {
		c.Incomplete = true
		c.Warnings = append(c.Warnings, "缺少测试步骤")
	}
	for _, s := range c.Steps {
		if strings.TrimSpace(s.Expected) == "" {
			c.Incomplete = true
			break
		}
	}
}

// rawBlock 把用例正文行拼回原文块：只去掉首尾空行，中间内容（表格、机器标记、空行）原样保留。
func rawBlock(body []string) string {
	return strings.Trim(strings.Join(body, "\n"), "\n")
}
