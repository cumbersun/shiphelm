package caseimport

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Meegle 脑图节点类型：11=用例标题、12=前置条件、13=步骤、14=预期。
const (
	meegleNodeCase   = 11
	meegleNodePre    = 12
	meegleNodeStep   = 13
	meegleNodeExpect = 14
)

// meegleNode Meegle 脑图树节点；nodeType 缺省表示分组中间层。
type meegleNode struct {
	ID   string `json:"id"`
	Text []struct {
		Text string `json:"text"`
	} `json:"text"`
	NodeType *int         `json:"nodeType"`
	Children []meegleNode `json:"children"`
}

// text 拼接节点 text 各段文本。
func (n meegleNode) text() string {
	var out string
	for _, t := range n.Text {
		out += t.Text
	}
	return out
}

// parseMeegleTree 解析 Meegle 脑图树 JSON。
func parseMeegleTree(input []byte) (*Set, error) {
	var env struct {
		SetID json.Number `json:"set_id"`
		Data  struct {
			Content []meegleNode `json:"content"`
		} `json:"data"`
	}
	if err := json.Unmarshal(input, &env); err != nil {
		return nil, fmt.Errorf("Meegle 脑图 JSON 解析失败: %w", err)
	}
	if len(env.Data.Content) == 0 {
		return nil, errors.New("Meegle 脑图缺少 data.content 根节点")
	}
	root := env.Data.Content[0]
	set := &Set{Kind: KindMeegleTree, Name: root.text()}
	setID := env.SetID.String()
	for _, ch := range root.Children {
		if ch.NodeType != nil {
			set.Warnings = append(set.Warnings, "根节点下出现非分组节点，已忽略："+ch.text())
			continue
		}
		set.Groups = append(set.Groups, meegleGroup(ch, setID))
	}
	return set, nil
}

// meegleGroup 递归构建分组树：无 nodeType 的中间层为分组，nodeType=11 为用例。
func meegleGroup(n meegleNode, setID string) *Group {
	g := &Group{Name: n.text()}
	for _, ch := range n.Children {
		switch {
		case ch.NodeType == nil:
			g.Children = append(g.Children, meegleGroup(ch, setID))
		case *ch.NodeType == meegleNodeCase:
			g.Cases = append(g.Cases, meegleCases(ch, setID)...)
		}
	}
	return g
}

// meegleCases 构建用例节点；多前置时按前置拆分，ExternalID 取「{用例id}:{前置id}」。
func meegleCases(n meegleNode, setID string) []Case {
	base := n.text()
	var pres []meegleNode
	for _, ch := range n.Children {
		if ch.NodeType != nil && *ch.NodeType == meegleNodePre {
			pres = append(pres, ch)
		}
	}
	if len(pres) == 0 {
		c := Case{ExternalID: n.ID, Title: base}
		if setID != "" {
			setCF(&c, "meegle_set_id", setID)
		}
		finalizeCase(&c)
		return []Case{c}
	}
	multi := len(pres) > 1
	cases := make([]Case, 0, len(pres))
	for i, pre := range pres {
		c := Case{
			ExternalID:   n.ID,
			Title:        splitTitle(base, i),
			Precondition: pre.text(),
		}
		if multi {
			c.ExternalID = n.ID + ":" + pre.ID
		}
		for _, stNode := range pre.Children {
			if stNode.NodeType == nil || *stNode.NodeType != meegleNodeStep {
				continue
			}
			step := Step{Step: stNode.text()}
			// 预期取步骤子节点中的第一个 14。
			for _, expNode := range stNode.Children {
				if expNode.NodeType != nil && *expNode.NodeType == meegleNodeExpect {
					step.Expected = expNode.text()
					break
				}
			}
			if step.Expected == "" {
				c.Warnings = append(c.Warnings, fmt.Sprintf("第 %d 步缺少预期", len(c.Steps)+1))
			}
			c.Steps = append(c.Steps, step)
		}
		if setID != "" {
			setCF(&c, "meegle_set_id", setID)
		}
		finalizeCase(&c)
		cases = append(cases, c)
	}
	return cases
}
