package caseimport

import (
	"encoding/json"
	"fmt"
	"strings"
)

// qcModule qc-infra 模块节点。
type qcModule struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ParentID string `json:"parentId"`
}

// qcCase qc-infra 用例条目；status 为执行态，忽略不入任何字段。
type qcCase struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Content  string            `json:"content"`
	Raw      string            `json:"raw"`
	ModuleID string            `json:"moduleId"`
	Meta     map[string]string `json:"meta"`
}

// parseQcInfra 解析 qc-infra {docKey}/cases JSON。
func parseQcInfra(input []byte) (*Set, error) {
	var env struct {
		Data struct {
			Cases    []qcCase   `json:"cases"`
			Modules  []qcModule `json:"modules"`
			DocTitle string     `json:"docTitle"`
			Dialect  string     `json:"dialect"`
		} `json:"data"`
	}
	if err := json.Unmarshal(input, &env); err != nil {
		return nil, fmt.Errorf("qc-infra 用例 JSON 解析失败: %w", err)
	}
	set := &Set{Kind: KindQcInfra, Name: env.Data.DocTitle}
	dialect := env.Data.Dialect

	// modules 的 parentId 关系构成分组树；父缺失时提升为根组。
	byID := make(map[string]*Group, len(env.Data.Modules))
	for _, m := range env.Data.Modules {
		byID[m.ID] = &Group{Name: m.Title}
	}
	for _, m := range env.Data.Modules {
		g := byID[m.ID]
		if parent := byID[m.ParentID]; m.ParentID != "" && parent != nil {
			parent.Children = append(parent.Children, g)
		} else {
			set.Groups = append(set.Groups, g)
		}
	}

	var orphan *Group
	for _, qc := range env.Data.Cases {
		c := buildQcInfraCase(qc, dialect, set)
		if g := byID[qc.ModuleID]; g != nil {
			g.Cases = append(g.Cases, c)
			continue
		}
		// 模块缺失时兜底挂「未分组」，避免丢用例。
		if orphan == nil {
			orphan = &Group{Name: "未分组"}
			set.Groups = append(set.Groups, orphan)
		}
		set.Warnings = append(set.Warnings, "用例 "+qc.ID+" 的模块 "+qc.ModuleID+" 不存在，已挂入「未分组」")
		orphan.Cases = append(orphan.Cases, c)
	}
	return set, nil
}

// buildQcInfraCase 构建单条用例：meta 专项键单独映射，其余键（用例编号除外）入 CustomFields；
// 步骤按 dialect 解析：ui 取 content 步骤表格，api 按 aacw 步骤/预期规则取 raw（空则 content）；
// api 线里正文是 ai-test-kit 写法的文档（qc-infra 把它按 aacw 入库）按 ATK 规则取，前置条件与其余字段也都在正文里。
func buildQcInfraCase(qc qcCase, dialect string, set *Set) Case {
	c := Case{ExternalID: qc.ID}
	c.Title, _ = stripBracketPrefix(qc.Title)
	for key, val := range qc.Meta {
		switch key {
		case "用例编号", "优先级", "前置条件", "覆盖维度", "类型":
		default:
			setCF(&c, key, val)
		}
	}
	c.Level = qc.Meta["优先级"]
	c.Precondition = qc.Meta["前置条件"]
	if v := qc.Meta["覆盖维度"]; v != "" {
		c.TestType = v
	} else {
		c.TestType = qc.Meta["类型"]
	}

	switch dialect {
	case "ui":
		c.TestObject = "UI"
		body := parseCaseBody(splitLines([]byte(qc.Content)), caseDesignStepKeys, caseDesignExpectKeys)
		if steps, ok := parseStepTable(body.table); ok {
			c.Steps = steps
		}
	case "api":
		src := qc.Raw
		if strings.TrimSpace(src) == "" {
			src = qc.Content
		}
		if isAtkBody(src) {
			applyAtkBody(&c, parseCaseBody(splitLines([]byte(src)), atkStepKeys, nil))
			break
		}
		c.TestObject = "API_HTTP"
		body := parseCaseBody(splitLines([]byte(src)), aacwStepKeys, aacwExpectKeys)
		pairSteps(body.steps, body.expects, &c)
	default:
		set.Warnings = append(set.Warnings, "未知 dialect「"+dialect+"」，用例 "+qc.ID+" 未解析步骤")
	}
	finalizeCase(&c)
	return c
}
