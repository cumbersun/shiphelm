package caseimport

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// 用例状态：md 集合逐条评审的结论，写在用例正文的「用例状态」字段行里（照 qc-infra 脑图页「正文写状态」）。
// 状态名、图标、行的形态与落位规则和前端 views/test-case/markdownFields.ts 是同一套，两边改动要同步。

// CaseStatusField 正文里承载状态的字段名。
const CaseStatusField = "用例状态"

// CaseStatusPassed 评审通过时给未标用例写的状态。
const CaseStatusPassed = "通过"

var caseStatuses = []struct{ name, icon string }{
	{"通过", "✅"}, {"不通过", "❌"}, {"存疑", "❓"}, {"挂起", "⏸️"}, {"作废", "⛔"},
	{"状态1", "🔵"}, {"状态2", "🟣"}, {"状态3", "🟠"},
}

var (
	statusLineRe = regexp.MustCompile(`^[ \t]*(?:-[ \t]*|\*\*)用例状态\*{0,2}[ \t]*[：:]`)
	typeLineRe   = regexp.MustCompile(`^[ \t]*(?:-[ \t]*|\*\*)类型\*{0,2}[ \t]*[：:]`)
	boldFieldRe  = regexp.MustCompile(`^\*\*.+?\*\*\s*[:：]`)
	dashFieldRe  = regexp.MustCompile(`^-\s`)
)

// 图标后面可能跟着的变体选择符（U+FE0F），比较前剥掉。
func stripVariant(s string) string { return strings.ReplaceAll(s, "️", "") }

// CaseStatusName 字段值 → 状态名：剥掉前导图标后整串相等才算，认不出返回空串（界面上按「未标」算）。
func CaseStatusName(value string) string {
	text := strings.TrimSpace(stripVariant(value))
	for _, s := range caseStatuses {
		if icon := stripVariant(s.icon); strings.HasPrefix(text, icon) {
			text = strings.TrimSpace(text[len(icon):])
			break
		}
	}
	for _, s := range caseStatuses {
		if s.name == text {
			return text
		}
	}
	return ""
}

func isFenceLine(line string) bool {
	return strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "```")
}

// bodyFieldForm 正文的字段形态：看第一条字段行是粗体还是短横，都没有按粗体。
func bodyFieldForm(body []string) string {
	for _, line := range body {
		if boldFieldRe.MatchString(line) {
			return "bold"
		}
		if dashFieldRe.MatchString(line) {
			return "dash"
		}
	}
	return "bold"
}

// writeStatusLine 在一条用例的正文行里写入状态行：先清掉旧状态行（代码围栏里的不算），再紧跟「类型」行之后插入，
// 没有类型行就落在正文第一行；行的形态随正文（粗体 `**用例状态**: ` / 短横 `- 用例状态：`）。其余行原样保留。
func writeStatusLine(body []string, icon, name string) []string {
	line := "**" + CaseStatusField + "**: " + icon + " " + name
	if bodyFieldForm(body) == "dash" {
		line = "- " + CaseStatusField + "：" + icon + " " + name
	}
	out := make([]string, 0, len(body)+1)
	inFence, at := false, -1
	for _, ln := range body {
		if isFenceLine(ln) {
			inFence = !inFence
			out = append(out, ln)
			continue
		}
		if !inFence && statusLineRe.MatchString(ln) {
			continue
		}
		out = append(out, ln)
		if !inFence && at < 0 && typeLineRe.MatchString(ln) {
			at = len(out)
		}
	}
	if at < 0 {
		at = 0
		for at < len(out) && strings.TrimSpace(out[at]) == "" {
			at++
		}
		if at == len(out) {
			at = 0
		}
	}
	out = append(out, "")
	copy(out[at+1:], out[at:])
	out[at] = line
	return out
}

// MarkUnmarkedCases 给没标状态的用例写上 status，返回新正文与被标的用例编号（文档顺序）。
// 「没标」与界面同口径：用例状态字段为空或认不出。只动被标用例的状态行，其余内容不改；没有可标的原样返回。
func MarkUnmarkedCases(kind Kind, text, status string) (string, []string, error) {
	icon := ""
	for _, s := range caseStatuses {
		if s.name == status {
			icon = s.icon
		}
	}
	if icon == "" {
		return "", nil, fmt.Errorf("未知的用例状态: %s", status)
	}
	if !EditSupported(kind) {
		return "", nil, fmt.Errorf("方言 %s 不支持标用例状态", kind)
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	set, err := Parse(kind, []byte(normalized))
	if err != nil {
		return "", nil, err
	}
	type block struct {
		line, end int
		id        string
	}
	var blocks []block
	WalkIDs(set, nil, func(_, _ string, c *Case) {
		if CaseStatusName(c.CustomFields[CaseStatusField]) == "" {
			blocks = append(blocks, block{c.Line, c.End, c.ExternalID})
		}
	})
	if len(blocks) == 0 {
		return text, nil, nil
	}
	lines := strings.Split(normalized, "\n")
	ids := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.end <= b.line || b.end > len(lines) {
			return "", nil, fmt.Errorf("用例块定位失败: %s", b.id)
		}
		ids = append(ids, b.id)
	}
	// 从后往前改，前面用例的行号不受影响
	sort.Slice(blocks, func(i, j int) bool { return blocks[i].line > blocks[j].line })
	for _, b := range blocks {
		body := writeStatusLine(lines[b.line+1:b.end], icon, status)
		lines = append(lines[:b.line+1], append(body, lines[b.end:]...)...)
	}
	return strings.Join(lines, "\n"), ids, nil
}

type statusScanLine struct {
	text   string
	status bool
}

// statusScanLines 拆成非空行，并标出代码围栏之外的用例状态行。
func statusScanLines(text string) []statusScanLine {
	var out []statusScanLine
	inFence := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if isFenceLine(line) {
			inFence = !inFence
			out = append(out, statusScanLine{text: line})
			continue
		}
		out = append(out, statusScanLine{text: line, status: !inFence && statusLineRe.MatchString(line)})
	}
	return out
}

// OnlyMissingStatusMarks 报告 pushed 相比 current 是否「只少了一些用例状态行」：其余各行逐行相同
// （换行风格与空行数量不计）。两份正文一样、pushed 多出状态行、状态值不同或别处有改动，都返回 false。
func OnlyMissingStatusMarks(pushed, current string) bool {
	p, c := statusScanLines(pushed), statusScanLines(current)
	i, missing := 0, 0
	for _, line := range c {
		if i < len(p) && p[i].text == line.text {
			i++
			continue
		}
		if !line.status {
			return false
		}
		missing++
	}
	return i == len(p) && missing > 0
}
