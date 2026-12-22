package caseimport

import "strings"

// parsePlain 纯文档只取集合名：第一个一级标题（代码块里的不算），不出分组和用例。
func parsePlain(input []byte) *Set {
	set := &Set{Kind: KindPlain}
	inFence := false
	for _, line := range splitLines(input) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if lvl, text := headingLevel(line); lvl == 1 && text != "" {
			set.Name = text
			break
		}
	}
	return set
}
