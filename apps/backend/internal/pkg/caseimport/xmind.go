package caseimport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
)

// XMind 导出（照 qc-infra `case_design_xmind.py` 与 aacw `_body_tree` 移植）：
// 用例集 → 模块 → 用例 → 子节点；同时写 content.json（XMind Zen/2020+）与 content.xml（XMind 8）。
// case_design 用例子树 = 前置条件 + 步骤（预期挂在对应步骤下），其余字段落备注；
// aacw 正文字段是开放集，子树按缩进与列表标记逐字还原，不做字段白名单。

type xmindNode struct {
	Title    string
	Notes    string
	Children []*xmindNode
}

func xmNode(title string, children ...*xmindNode) *xmindNode {
	t := strings.TrimSpace(title)
	if t == "" {
		t = "（空）"
	}
	n := &xmindNode{Title: t}
	for _, c := range children {
		if c != nil {
			n.Children = append(n.Children, c)
		}
	}
	return n
}

// XMindSupported 两个 tradeui md 方言都可导出。
func XMindSupported(kind Kind) bool { return EditSupported(kind) }

// BuildXMind 解析结果 → .xmind 文件字节（zip）。title 为根节点/sheet 标题（空取 set.Name）。
func BuildXMind(set *Set, title string) ([]byte, error) {
	if strings.TrimSpace(title) == "" {
		title = set.Name
	}
	if strings.TrimSpace(title) == "" {
		title = "测试用例"
	}
	root := xmNode(title)
	var build func(g *Group) *xmindNode
	build = func(g *Group) *xmindNode {
		n := xmNode(g.Name)
		n.Notes = strings.TrimSpace(g.Description) // aacw「接口前提」等分组说明落模块备注
		// 直属用例在前、子模块在后——与文档「模块标题→用例→子模块标题」的书写顺序一致
		for i := range g.Cases {
			n.Children = append(n.Children, xmindCaseNode(set.Kind, &g.Cases[i]))
		}
		for _, c := range g.Children {
			n.Children = append(n.Children, build(c))
		}
		return n
	}
	for _, g := range set.Groups {
		root.Children = append(root.Children, build(g))
	}

	buf := &bytes.Buffer{}
	z := zip.NewWriter(buf)
	write := func(name string, data []byte) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	contentJSON, err := json.Marshal(xmindJSON(root, title))
	if err != nil {
		return nil, err
	}
	files := []struct {
		name string
		data []byte
	}{
		{"content.json", contentJSON},
		{"metadata.json", []byte(`{"creator":{"name":"Codrive 用例平台"}}`)},
		{"manifest.json", []byte(`{"file-entries":{"content.json":{},"content.xml":{},"metadata.json":{}}}`)},
		{"content.xml", []byte(xmindXML(root, title))},
		{"META-INF/manifest.xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>` +
			`<manifest xmlns="urn:xmind:xmap:xmlns:manifest:1.0">` +
			`<file-entry full-path="content.xml" media-type="text/xml"/>` +
			`<file-entry full-path="META-INF/" media-type=""/>` +
			`<file-entry full-path="META-INF/manifest.xml" media-type="text/xml"/>` +
			`</manifest>`)},
	}
	for _, f := range files {
		if err := write(f.name, f.data); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// xmindCaseNode 用例 → 节点：标题 `编号 名称`；case_design 结构化子树，aacw 原文逐字树。
func xmindCaseNode(kind Kind, c *Case) *xmindNode {
	title := strings.TrimSpace(strings.TrimSpace(c.ExternalID) + " " + strings.TrimSpace(c.Title))
	if kind == KindAacw {
		return xmNode(title, xmindBodyTree(c.Raw)...)
	}
	n := xmNode(title)
	if pre := strings.TrimSpace(c.Precondition); pre != "" {
		n.Children = append(n.Children, xmNode("前置条件："+pre))
	}
	for i, s := range c.Steps {
		var kids []*xmindNode
		if e := strings.TrimSpace(s.Expected); e != "" {
			kids = append(kids, xmNode("预期："+e))
		}
		prefix := "步骤："
		if len(c.Steps) > 1 {
			prefix = fmt.Sprintf("%d. ", i+1)
		}
		if strings.TrimSpace(s.Step) != "" {
			n.Children = append(n.Children, xmNode(prefix+strings.TrimSpace(s.Step), kids...))
		} else {
			n.Children = append(n.Children, kids...) // 只有预期没步骤：预期直接挂用例下，不丢内容
		}
	}
	var notes []string
	if v := strings.TrimSpace(c.Level); v != "" {
		notes = append(notes, "优先级："+v)
	}
	if v := strings.TrimSpace(c.TestType); v != "" {
		notes = append(notes, "类型："+v)
	}
	for _, k := range sortedKeys(c.CustomFields) {
		if v := strings.TrimSpace(c.CustomFields[k]); v != "" {
			notes = append(notes, k+"："+v)
		}
	}
	n.Notes = strings.Join(notes, "\n")
	return n
}

var xmindListMarkerRe = regexp.MustCompile(`^(?:[-*+]|\d+[.、)）])\s+`)

// xmindBodyTree aacw 用例正文 → 子节点列表：按缩进还原层级（只比大小，不假设步长），剥行首列表标记；
// 代码围栏整段作一个节点。
func xmindBodyTree(body string) []*xmindNode {
	root := &xmindNode{}
	type frame struct {
		indent int
		node   *xmindNode
	}
	stack := []frame{{-1, root}}
	attach := func(indent int, text string) {
		for len(stack) > 1 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		n := xmNode(text)
		parent := stack[len(stack)-1].node
		parent.Children = append(parent.Children, n)
		stack = append(stack, frame{indent, n})
	}
	var fence []string
	fenceIndent := 0
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimLeft(line, " \t")
		if fence != nil {
			fence = append(fence, line)
			if strings.HasPrefix(trimmed, "```") {
				attach(fenceIndent, strings.Join(fence, "\n"))
				fence = nil
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(trimmed)
		if strings.HasPrefix(trimmed, "```") {
			fence, fenceIndent = []string{line}, indent
			continue
		}
		attach(indent, xmindListMarkerRe.ReplaceAllString(strings.TrimSpace(line), ""))
	}
	if fence != nil {
		attach(fenceIndent, strings.Join(fence, "\n"))
	}
	return root.Children
}

type xmindJSONTopic struct {
	ID             string                       `json:"id"`
	Class          string                       `json:"class"`
	Title          string                       `json:"title"`
	StructureClass string                       `json:"structureClass,omitempty"`
	Notes          map[string]any               `json:"notes,omitempty"`
	Children       map[string][]*xmindJSONTopic `json:"children,omitempty"`
}

func xmindJSON(root *xmindNode, sheetTitle string) []map[string]any {
	seq := 0
	var conv func(n *xmindNode) *xmindJSONTopic
	conv = func(n *xmindNode) *xmindJSONTopic {
		seq++
		t := &xmindJSONTopic{ID: fmt.Sprintf("gt%06d", seq), Class: "topic", Title: n.Title}
		if n.Notes != "" {
			t.Notes = map[string]any{"plain": map[string]any{"content": n.Notes}}
		}
		if len(n.Children) > 0 {
			kids := make([]*xmindJSONTopic, 0, len(n.Children))
			for _, c := range n.Children {
				kids = append(kids, conv(c))
			}
			t.Children = map[string][]*xmindJSONTopic{"attached": kids}
		}
		return t
	}
	top := conv(root)
	top.StructureClass = "org.xmind.ui.logic.right"
	return []map[string]any{{"id": "gtsheet1", "class": "sheet", "title": sheetTitle, "rootTopic": top}}
}

func xmindXML(root *xmindNode, sheetTitle string) string {
	seq := 0
	var b strings.Builder
	esc := func(s string) string {
		var out bytes.Buffer
		_ = xml.EscapeText(&out, []byte(s))
		return out.String()
	}
	var conv func(n *xmindNode)
	conv = func(n *xmindNode) {
		seq++
		fmt.Fprintf(&b, `<topic id="gx%06d"><title>%s</title>`, seq, esc(n.Title))
		if n.Notes != "" {
			fmt.Fprintf(&b, "<notes><plain>%s</plain></notes>", esc(n.Notes))
		}
		if len(n.Children) > 0 {
			b.WriteString(`<children><topics type="attached">`)
			for _, c := range n.Children {
				conv(c)
			}
			b.WriteString("</topics></children>")
		}
		b.WriteString("</topic>")
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>`)
	b.WriteString(`<xmap-content xmlns="urn:xmind:xmap:xmlns:content:2.0" version="2.0">`)
	b.WriteString(`<sheet id="gxsheet1">`)
	conv(root)
	fmt.Fprintf(&b, "<title>%s</title></sheet></xmap-content>", esc(sheetTitle))
	return b.String()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
