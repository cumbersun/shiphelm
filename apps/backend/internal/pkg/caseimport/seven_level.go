package caseimport

import "fmt"

// svBranch 七级标题方言中一个前置分支及其步骤链。
type svBranch struct {
	pre   string
	steps []Step
	warns []string
}

// parseSevenLevel 解析 C 族七级标题 MD：####=用例、#####=前置、######=步骤、#######=预期。
func parseSevenLevel(input []byte) (*Set, error) {
	set := &Set{Kind: KindSevenLevel}
	var g1, g2 *Group
	var caseTitle string
	var branches []svBranch
	inCase := false

	flush := func() {
		if !inCase {
			return
		}
		target := g2
		if target == nil {
			target = g1
		}
		if target == nil {
			set.Warnings = append(set.Warnings, "用例「"+caseTitle+"」缺少所属分组，已丢弃")
		} else {
			target.Cases = append(target.Cases, buildSevenLevelCases(caseTitle, branches)...)
		}
		inCase, caseTitle, branches = false, "", nil
	}

	for _, line := range splitLines(input) {
		lvl, text := headingLevel(line)
		switch lvl {
		case 1:
			flush()
			if set.Name == "" {
				set.Name = text
			}
		case 2:
			flush()
			g1 = &Group{Name: text}
			set.Groups = append(set.Groups, g1)
			g2 = nil
		case 3:
			flush()
			g2 = &Group{Name: text}
			if g1 != nil {
				g1.Children = append(g1.Children, g2)
			} else {
				set.Groups = append(set.Groups, g2)
			}
		case 4:
			flush()
			inCase = true
			caseTitle = text
		case 5:
			if inCase {
				branches = append(branches, svBranch{pre: text})
			}
		case 6:
			if !inCase {
				continue
			}
			if len(branches) == 0 {
				// 容错：步骤出现在任何前置之前时挂到空前置分支。
				branches = append(branches, svBranch{})
			}
			br := &branches[len(branches)-1]
			br.steps = append(br.steps, Step{Step: text})
		case 7:
			if !inCase || len(branches) == 0 {
				continue
			}
			br := &branches[len(branches)-1]
			if len(br.steps) == 0 {
				br.warns = append(br.warns, "预期缺少对应步骤，已忽略："+text)
				continue
			}
			last := &br.steps[len(br.steps)-1]
			if last.Expected == "" {
				last.Expected = text
			} else {
				br.warns = append(br.warns, "同一步骤出现多条预期，已忽略多余预期")
			}
		}
	}
	flush()
	return set, nil
}

// buildSevenLevelCases 按前置分支拆分用例：首条不加后缀，其后标题追加「（2）（3）…」。
func buildSevenLevelCases(title string, branches []svBranch) []Case {
	if len(branches) == 0 {
		c := Case{Title: title}
		finalizeCase(&c)
		return []Case{c}
	}
	cases := make([]Case, 0, len(branches))
	for i, br := range branches {
		c := Case{
			Title:        splitTitle(title, i),
			Precondition: br.pre,
			Steps:        br.steps,
			Warnings:     br.warns,
		}
		for n, s := range c.Steps {
			if s.Expected == "" {
				c.Warnings = append(c.Warnings, fmt.Sprintf("第 %d 步缺少预期", n+1))
			}
		}
		finalizeCase(&c)
		cases = append(cases, c)
	}
	return cases
}
