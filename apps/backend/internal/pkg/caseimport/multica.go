package caseimport

import (
	"regexp"
	"strings"
)

var (
	// multicaCaseHeadingRe 三级标题「TC-001 标题」/「ADD-012 标题」：字母编号 + 空格 + 标题。
	multicaCaseHeadingRe = regexp.MustCompile(`^([A-Za-z]+-\d+)\s+(.+)$`)
	// multicaCaseHeadingLineRe 文档级识别用：某一行是 `### 编号 标题`。
	multicaCaseHeadingLineRe = regexp.MustCompile(`(?m)^### [A-Za-z]+-\d+\s`)
	// multicaMetaLineRe 用例标题下的「- 键：值」元信息行（全/半角冒号）。
	multicaMetaLineRe = regexp.MustCompile(`^-\s+([^：:]+?)\s*[：:]\s*(.*)$`)
	// multicaStepRe 步骤小节里顶格的「1. 步骤」。
	multicaStepRe = regexp.MustCompile(`^\d+[.、]\s+(.*)$`)
	// multicaExpectRe 步骤下缩进的「- 预期（场景）：文本」/「- 预期：文本」。
	multicaExpectRe = regexp.MustCompile(`^\s+-\s+预期(?:[（(]([^）)]*)[）)])?\s*[：:]\s*(.*)$`)
	// multicaSubItemRe 步骤下其它缩进子项，并入步骤文本。
	multicaSubItemRe = regexp.MustCompile(`^\s+-\s+(.*)$`)
)

const (
	multicaSectionPre   = "前置条件"
	multicaSectionSteps = "测试步骤与预期结果"
	multicaMetaModule   = "模块"
	multicaMetaLevel    = "优先级"
	multicaMetaType     = "用例类型"
)

// isMultica Multica 导出用例集的文档特征：`### 编号 标题` 用例 + `#### 测试步骤与预期结果` 小节。
func isMultica(text string) bool {
	return strings.Contains(text, "#### "+multicaSectionSteps) && multicaCaseHeadingLineRe.MatchString(text)
}

// parseMultica 解析 D 族 Multica 导出的用例集 MD：
// `#`=集合名，`##`=一级分组，`### 编号 标题`=用例；标题下 `- 键：值` 为元信息——
// 「模块」作一级分组下的二级分组（同名复用，没有就直挂一级分组）、「优先级」→等级、「用例类型」→类型、其余进自定义字段；
// `####` 小节：「前置条件」→前置条件、「测试步骤与预期结果」→步骤（顶格编号项为步骤，缩进 `- 预期（场景）：` 为预期，一步多条按行合并），
// 其余小节（测试数据 / 需求与设计依据 / 涉及接口 / 接口契约 / 执行参考 …）原文进自定义字段。代码围栏内的行不参与结构识别。
func parseMultica(input []byte) (*Set, error) {
	set := &Set{Kind: KindMultica}
	lines := splitLines(input)
	var g1 *Group
	moduleGroups := map[*Group]map[string]*Group{}
	var cur *Case
	var body []string
	inFence := false

	flush := func(end int) {
		if cur == nil {
			return
		}
		module := fillMulticaCase(cur, body)
		cur.Raw = rawBlock(body)
		cur.End = end
		if g1 == nil {
			set.Warnings = append(set.Warnings, "用例 "+cur.ExternalID+" 缺少所属分组，已丢弃")
		} else {
			target := g1
			if module != "" {
				target = multicaModuleGroup(g1, moduleGroups, module, cur.Line)
			}
			target.Cases = append(target.Cases, *cur)
		}
		cur, body = nil, nil
	}

	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			if cur != nil {
				body = append(body, line)
			}
			continue
		}
		if inFence {
			if cur != nil {
				body = append(body, line)
			}
			continue
		}
		lvl, text := headingLevel(line)
		switch {
		case lvl == 1:
			flush(i)
			if set.Name == "" {
				set.Name = text
			}
		case lvl == 2:
			flush(i)
			g1 = &Group{Name: text, Line: i}
			set.Groups = append(set.Groups, g1)
		case lvl == 3:
			flush(i)
			if m := multicaCaseHeadingRe.FindStringSubmatch(text); m != nil {
				cur = &Case{ExternalID: m[1], Title: strings.TrimSpace(m[2]), Line: i}
			}
		case lvl >= 4:
			if cur != nil {
				body = append(body, line)
			}
		default:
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

// multicaModuleGroup 取（或建）一级分组下名为 module 的二级分组。
func multicaModuleGroup(parent *Group, index map[*Group]map[string]*Group, module string, line int) *Group {
	byName := index[parent]
	if byName == nil {
		byName = map[string]*Group{}
		index[parent] = byName
	}
	if g := byName[module]; g != nil {
		return g
	}
	g := &Group{Name: module, Line: line}
	parent.Children = append(parent.Children, g)
	byName[module] = g
	return g
}

// fillMulticaCase 回填用例正文：标题下的元信息行与各 `####` 小节；返回「模块」值供分组。
func fillMulticaCase(c *Case, body []string) string {
	module := ""
	section := "" // 当前 #### 小节名；空 = 标题下的元信息区
	var secLines []string
	var sections [][2]string
	closeSection := func() {
		if section == "" {
			return
		}
		sections = append(sections, [2]string{section, rawBlock(secLines)})
		section, secLines = "", nil
	}
	inFence := false
	for _, line := range body {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		} else if !inFence {
			if lvl, text := headingLevel(line); lvl == 4 {
				closeSection()
				section = text
				continue
			}
		}
		if section != "" {
			secLines = append(secLines, line)
			continue
		}
		if m := multicaMetaLineRe.FindStringSubmatch(line); m != nil {
			key, val := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			switch key {
			case multicaMetaModule:
				module = val
			case multicaMetaLevel:
				c.Level = val
			case multicaMetaType:
				c.TestType = val
			default:
				setCF(c, key, val)
			}
		}
	}
	closeSection()
	for _, s := range sections {
		switch s[0] {
		case multicaSectionPre:
			c.Precondition = s[1]
		case multicaSectionSteps:
			c.Steps = parseMulticaSteps(strings.Split(s[1], "\n"), c)
		default:
			setCF(c, s[0], s[1])
		}
	}
	finalizeCase(c)
	return module
}

// parseMulticaSteps 「测试步骤与预期结果」小节：顶格编号项开新步骤，缩进「- 预期（场景）：」并入该步预期
// （场景名保留为「场景：」前缀，一步多条按行合并），其它缩进子项与续行并入步骤文本。
func parseMulticaSteps(lines []string, c *Case) []Step {
	var steps []Step
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := multicaStepRe.FindStringSubmatch(line); m != nil {
			steps = append(steps, Step{Step: strings.TrimSpace(m[1])})
			continue
		}
		if len(steps) == 0 {
			c.Warnings = append(c.Warnings, "步骤小节里首个编号步骤之前的内容已忽略："+strings.TrimSpace(line))
			continue
		}
		last := &steps[len(steps)-1]
		if m := multicaExpectRe.FindStringSubmatch(line); m != nil {
			text := strings.TrimSpace(m[2])
			if label := strings.TrimSpace(m[1]); label != "" {
				text = label + "：" + text
			}
			last.Expected = joinLines(last.Expected, text)
			continue
		}
		if m := multicaSubItemRe.FindStringSubmatch(line); m != nil {
			last.Step = joinLines(last.Step, strings.TrimSpace(m[1]))
			continue
		}
		last.Step = joinLines(last.Step, strings.TrimSpace(line))
	}
	return steps
}

func joinLines(base, add string) string {
	if base == "" {
		return add
	}
	return base + "\n" + add
}
