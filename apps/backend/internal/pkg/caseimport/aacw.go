package caseimport

import "strings"

var (
	aacwStepKeys   = map[string]bool{"步骤": true}
	aacwExpectKeys = map[string]bool{"预期": true}
)

// aacwSectionMarker 结构大节标记：产地（合并 / 台账渲染）在「覆盖小结 / 待确认」这类非模块大节的
// 标题后 3 行内写出，整段剪除；用户在脑图上新建的空模块永远不带它（与 qc-infra `是结构大节` 同口径）。
const aacwSectionMarker = "<!-- 结构大节 -->"

func aacwIsSection(lines []string, headingIdx int) bool {
	for k := headingIdx + 1; k < len(lines) && k <= headingIdx+3; k++ {
		if lvl, _ := headingLevel(lines[k]); lvl > 0 {
			return false // 标记只认本标题名下的，下一节的标记不算
		}
		if strings.Contains(lines[k], aacwSectionMarker) {
			return true
		}
	}
	return false
}

// parseAacw 解析 B 族 tradeui API 方言 MD（aacw）。空分组保留，结构大节按标记剪除。
func parseAacw(input []byte) (*Set, error) {
	set := &Set{Kind: KindAacw}
	lines := splitLines(input)
	var iface, sub *Group
	var cur *Case
	var body []string
	var desc []string
	collectingDesc := false
	skipLevel := 0

	flushDesc := func() {
		if collectingDesc && iface != nil {
			block := strings.TrimRight(strings.TrimLeft(strings.Join(desc, "\n"), "\n"), "\n \t")
			if iface.Description == "" {
				iface.Description = block
			} else {
				iface.Description += "\n\n" + block
			}
		}
		desc = nil
		collectingDesc = false
	}
	flush := func(end int) {
		if cur == nil {
			return
		}
		fillAacwCase(cur, body, sub, iface)
		cur.Raw = rawBlock(body)
		cur.End = end
		target := sub
		if target == nil {
			target = iface
		}
		if target == nil {
			set.Warnings = append(set.Warnings, "用例 "+cur.ExternalID+" 缺少所属接口，已丢弃")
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
			flush(i)
			flushDesc()
			if (lvl == 2 || lvl == 3) && aacwIsSection(lines, i) {
				set.Sections = append(set.Sections, Section{Title: text, Level: lvl, Line: i})
				skipLevel = lvl
				continue
			}
		} else if skipLevel > 0 {
			continue
		}
		switch lvl {
		case 1:
			if set.Name == "" {
				set.Name = text
			}
		case 2:
			iface = &Group{Name: text, Line: i}
			set.Groups = append(set.Groups, iface)
			sub = nil
		case 3:
			sub = &Group{Name: text, Line: i}
			if iface != nil {
				iface.Children = append(iface.Children, sub)
			} else {
				set.Groups = append(set.Groups, sub)
			}
		case 4:
			if strings.HasPrefix(text, "接口前提") {
				// 收集其下直到下一个标题的全部行，作为接口组交接上下文。
				collectingDesc = true
				continue
			}
			if id, title, ok := parseTCHeading(text); ok {
				cur = &Case{ExternalID: id, Title: title, TestObject: "API_HTTP", Line: i}
			}
		case 0:
			if collectingDesc {
				desc = append(desc, line)
				continue
			}
			if strings.TrimSpace(line) == "---" && cur != nil {
				flush(i + 1)
				continue
			}
			if cur != nil {
				body = append(body, line)
			}
		}
	}
	flush(len(lines))
	flushDesc()
	return set, nil
}

// fillAacwCase 按 aacw 字段映射回填用例正文；预期条目内的机器标记原样保留。
func fillAacwCase(c *Case, body []string, sub, iface *Group) {
	if sub != nil {
		// 类型子组名作 TestType 默认值，**类型** 字段优先。
		c.TestType = sub.Name
	}
	b := parseCaseBody(body, aacwStepKeys, aacwExpectKeys)
	for _, kv := range b.fields {
		key, val := kv[0], kv[1]
		switch key {
		case "类型":
			c.TestType = val
		case "优先级":
			c.Level = val
		case "前置条件":
			c.Precondition = val
		default:
			setCF(c, key, val)
		}
	}
	pairSteps(b.steps, b.expects, c)
	if iface != nil {
		setCF(c, "接口", iface.Name)
	}
	finalizeCase(c)
}
