package caseimport

import (
	"regexp"
	"strings"
)

var (
	// atkCaseHeadingRe 用例标题文本「TC-001 标题」/「MF-001 标题」：字母编号 + 连字符 + 数字 + 空格 + 标题，不带冒号。
	atkCaseHeadingRe = regexp.MustCompile(`^([A-Za-z]+-\d+)\s+(.+)$`)
	// atkCaseHeadingLineRe 文档级识别用：某一行是 `## ~ ###### 编号 标题`。
	atkCaseHeadingLineRe = regexp.MustCompile(`(?m)^#{2,6} [A-Za-z]+-\d+\s`)
	// atkBreakRe 步骤表格一格里分隔多条内容的 <br>。
	atkBreakRe = regexp.MustCompile(`(?i)\s*<br\s*/?>\s*`)

	atkStepKeys = map[string]bool{atkFieldSteps: true}
)

const (
	atkFieldModule = "所属模块"
	atkFieldLevel  = "优先级"
	atkFieldType   = "类型"
	atkFieldPre    = "前置条件"
	atkFieldSteps  = "测试步骤"
)

// isAtk ai-test-kit 原生产物的文档特征：`### TC-001 标题` 形态的用例标题 + 「**测试步骤**」字段（其下是步骤表格）。
// Multica 用例集的用例标题同形，但它的步骤在 `#### 测试步骤与预期结果` 小节里，Detect 先判 Multica。
func isAtk(text string) bool {
	return isAtkBody(text) && atkCaseHeadingLineRe.MatchString(text)
}

// isAtkBody 一条用例的正文是不是 ATK 写法：步骤由「**测试步骤**」字段引出（aacw 是「**步骤**」）。
func isAtkBody(body string) bool {
	return strings.Contains(body, "**"+atkFieldSteps+"**")
}

// parseAtk 解析 E 族 ai-test-kit（ATK）原生产物 MD：
// `#`=集合名；2~6 级标题里形如 `### TC-001 标题` 的是用例（编号作 external_id），其余是分组，按标题级别嵌套
// （`## 模块` → `### 子模块`），用例挂在它上方最近的分组下。用例正文是 `- **键**: 值` 字段行，映射见 applyAtkBody。
func parseAtk(input []byte) (*Set, error) {
	set := &Set{Kind: KindAtk}
	lines := splitLines(input)
	type frame struct {
		level int
		group *Group
	}
	var stack []frame // 当前位置的分组链，栈顶是最深的那个
	var cur *Case
	var body []string

	flush := func(end int) {
		if cur == nil {
			return
		}
		applyAtkBody(cur, parseCaseBody(body, atkStepKeys, nil))
		finalizeCase(cur)
		cur.Raw = rawBlock(body)
		cur.End = end
		if len(stack) == 0 {
			set.Warnings = append(set.Warnings, "用例 "+cur.ExternalID+" 缺少所属分组，已丢弃")
		} else {
			owner := stack[len(stack)-1].group
			owner.Cases = append(owner.Cases, *cur)
		}
		cur, body = nil, nil
	}

	for i, line := range lines {
		lvl, text := headingLevel(line)
		switch {
		case lvl == 1:
			flush(i)
			if set.Name == "" {
				set.Name = text
			}
		case lvl >= 2:
			flush(i)
			if m := atkCaseHeadingRe.FindStringSubmatch(text); m != nil {
				cur = &Case{ExternalID: m[1], Title: strings.TrimSpace(m[2]), Line: i}
				continue
			}
			for len(stack) > 0 && stack[len(stack)-1].level >= lvl {
				stack = stack[:len(stack)-1]
			}
			g := &Group{Name: text, Line: i}
			if len(stack) == 0 {
				set.Groups = append(set.Groups, g)
			} else {
				parent := stack[len(stack)-1].group
				parent.Children = append(parent.Children, g)
			}
			stack = append(stack, frame{level: lvl, group: g})
		default:
			if cur != nil {
				body = append(body, line)
			}
		}
	}
	flush(len(lines))
	return set, nil
}

// applyAtkBody 把 ATK 用例正文回填到用例上（md 方言与 qc-infra 链接通道共用，不做草稿判定）：
// 「优先级」→等级、「类型」→类型、「前置条件」→前置条件；「测试步骤」下的 `| # | 操作 | 期望结果 |` 表格→步骤，
// 一格里用 <br> 分隔的多条内容还原成换行；「所属模块」与标题层级重复不保留；
// 其余字段（测试场景 / test_type / test_data / 来源 …）进自定义字段。
func applyAtkBody(c *Case, b caseBody) {
	for _, kv := range b.fields {
		key, val := kv[0], kv[1]
		switch key {
		case atkFieldModule:
		case atkFieldLevel:
			c.Level = val
		case atkFieldType:
			c.TestType = val
		case atkFieldPre:
			c.Precondition = val
		default:
			setCF(c, key, val)
		}
	}
	if steps, ok := parseStepTable(b.table); ok {
		for i := range steps {
			steps[i].Step = atkCell(steps[i].Step)
			steps[i].Expected = atkCell(steps[i].Expected)
		}
		c.Steps = steps
	}
}

func atkCell(cell string) string {
	return strings.TrimSpace(atkBreakRe.ReplaceAllString(cell, "\n"))
}
