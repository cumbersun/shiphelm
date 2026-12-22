package caseimport

import (
	"regexp"
	"strings"
)

var (
	caseDesignStepKeys   = map[string]bool{"测试步骤": true}
	caseDesignExpectKeys = map[string]bool{"预期结果": true}
	// caseDesignSectionRe 结构大节（非模块，不入分组树）：文档信息 / 一、二、 / 1.1 数字小节 / 模块总览 / AI 自检报告。
	// 与 qc-infra `SECTION_TITLE_RE` 同口径；其下直到同级或更高级标题的内容整段忽略。
	caseDesignSectionRe = regexp.MustCompile(`^(测试用例文档信息|[一二三四五六七八九十]+[、.]|\d+\.\d+|模块总览|AI\s*自检报告)`)
)

// parseCaseDesign 解析 A 族 tradeui UI 方言 MD（case_design）。
// 空分组保留（用户在脑图上新建的模块天生没有用例），结构大节按标题白名单剪除。
func parseCaseDesign(input []byte) (*Set, error) {
	set := &Set{Kind: KindCaseDesign}
	lines := splitLines(input)
	var g1, g2 *Group
	var cur *Case
	var body []string
	skipLevel := 0 // >0：正处于结构大节内，忽略其下更深的标题与正文

	flush := func(end int) {
		if cur == nil {
			return
		}
		fillCaseDesignCase(cur, body)
		cur.Raw = rawBlock(body)
		cur.End = end
		target := g2
		if target == nil {
			target = g1
		}
		if target == nil {
			set.Warnings = append(set.Warnings, "用例 "+cur.ExternalID+" 缺少所属模块，已丢弃")
		} else {
			target.Cases = append(target.Cases, *cur)
		}
		cur, body = nil, nil
	}

	for i, line := range lines {
		lvl, text := headingLevel(line)
		if lvl > 0 {
			if skipLevel > 0 && lvl > skipLevel {
				continue
			}
			skipLevel = 0
			if lvl <= 3 && caseDesignSectionRe.MatchString(text) {
				flush(i)
				skipLevel = lvl
				continue
			}
		} else if skipLevel > 0 {
			continue
		}
		switch lvl {
		case 1:
			flush(i)
			if set.Name == "" {
				set.Name = text
			}
		case 2:
			flush(i)
			g1 = &Group{Name: text, Line: i}
			set.Groups = append(set.Groups, g1)
			g2 = nil
		case 3:
			flush(i)
			g2 = &Group{Name: text, Line: i}
			if g1 != nil {
				g1.Children = append(g1.Children, g2)
			} else {
				set.Groups = append(set.Groups, g2)
			}
		case 4:
			flush(i)
			if id, title, ok := parseTCHeading(text); ok {
				clean, prefix := stripBracketPrefix(title)
				// 标题前缀 [xxx] 作 TestType 回退值，覆盖维度字段优先。
				cur = &Case{ExternalID: id, Title: clean, TestType: prefix, TestObject: "UI", Line: i}
			}
		default:
			if lvl > 0 {
				continue
			}
			if strings.TrimSpace(line) == "---" {
				flush(i + 1)
				continue
			}
			if cur != nil {
				body = append(body, line)
			}
		}
	}
	flush(len(lines))
	return set, nil
}

// fillCaseDesignCase 按 case_design 字段映射回填用例正文。
func fillCaseDesignCase(c *Case, body []string) {
	b := parseCaseBody(body, caseDesignStepKeys, caseDesignExpectKeys)
	for _, kv := range b.fields {
		key, val := kv[0], kv[1]
		switch key {
		case "用例编号": // 与标题中的 ExternalID 重复，忽略
		case "优先级":
			c.Level = val
		case "前置条件":
			c.Precondition = val
		case "覆盖维度":
			c.TestType = val
			setCF(c, key, val)
		default:
			setCF(c, key, val)
		}
	}
	if steps, ok := parseStepTable(b.table); ok {
		c.Steps = steps
	} else {
		pairSteps(b.steps, b.expects, c)
	}
	finalizeCase(c)
}
