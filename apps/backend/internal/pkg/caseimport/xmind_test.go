package caseimport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func readZipEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	for _, f := range r.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open %s: %v", name, err)
			}
			defer rc.Close()
			b, _ := io.ReadAll(rc)
			return b
		}
	}
	t.Fatalf("zip entry %s missing", name)
	return nil
}

type xmTopic struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Notes *struct {
		Plain struct {
			Content string `json:"content"`
		} `json:"plain"`
	} `json:"notes"`
	Children *struct {
		Attached []xmTopic `json:"attached"`
	} `json:"children"`
}

func findTopic(topics []xmTopic, prefix string) *xmTopic {
	for i := range topics {
		if strings.HasPrefix(topics[i].Title, prefix) {
			return &topics[i]
		}
		if topics[i].Children != nil {
			if hit := findTopic(topics[i].Children.Attached, prefix); hit != nil {
				return hit
			}
		}
	}
	return nil
}

func TestBuildXMindCaseDesign(t *testing.T) {
	set := mustParse(t, KindCaseDesign, "case_design_ui.md")
	data, err := BuildXMind(set, "")
	if err != nil {
		t.Fatalf("BuildXMind: %v", err)
	}
	var sheets []struct {
		Title     string  `json:"title"`
		RootTopic xmTopic `json:"rootTopic"`
	}
	if err := json.Unmarshal(readZipEntry(t, data, "content.json"), &sheets); err != nil {
		t.Fatalf("content.json: %v", err)
	}
	root := sheets[0].RootTopic
	if root.Title != set.Name || sheets[0].Title != set.Name || root.Children == nil || len(root.Children.Attached) != 1 {
		t.Fatalf("root = %+v", root)
	}
	mod := root.Children.Attached[0]
	if !strings.HasPrefix(mod.Title, "M01") || mod.Children == nil || len(mod.Children.Attached) != 4 {
		t.Fatalf("module = %+v", mod)
	}
	c := findTopic(root.Children.Attached, "TC_M01_001 ")
	if c == nil || c.Children == nil {
		t.Fatal("case TC_M01_001 missing")
	}
	kids := c.Children.Attached
	if !strings.HasPrefix(kids[0].Title, "前置条件：") || !strings.HasPrefix(kids[1].Title, "1. ") || kids[1].Children == nil ||
		!strings.HasPrefix(kids[1].Children.Attached[0].Title, "预期：") || len(kids) != 5 {
		t.Fatalf("case children = %+v", kids)
	}
	if c.Notes == nil || !strings.Contains(c.Notes.Plain.Content, "优先级：P1") || !strings.Contains(c.Notes.Plain.Content, "用例来源：PRD方向性") {
		t.Fatalf("notes = %+v", c.Notes)
	}
	// XMind 8 的 content.xml 必须是合法 XML，且根标题一致。
	var doc struct {
		XMLName xml.Name `xml:"xmap-content"`
		Sheet   struct {
			Topic struct {
				Title string `xml:"title"`
			} `xml:"topic"`
		} `xml:"sheet"`
	}
	if err := xml.Unmarshal(readZipEntry(t, data, "content.xml"), &doc); err != nil || doc.Sheet.Topic.Title != set.Name {
		t.Fatalf("content.xml: err %v title %q", err, doc.Sheet.Topic.Title)
	}
	for _, name := range []string{"metadata.json", "manifest.json", "META-INF/manifest.xml"} {
		readZipEntry(t, data, name)
	}
}

func TestBuildXMindAacwRawTree(t *testing.T) {
	set := mustParse(t, KindAacw, "aacw_api.md")
	data, err := BuildXMind(set, "")
	if err != nil {
		t.Fatalf("BuildXMind: %v", err)
	}
	var sheets []struct {
		RootTopic xmTopic `json:"rootTopic"`
	}
	if err := json.Unmarshal(readZipEntry(t, data, "content.json"), &sheets); err != nil {
		t.Fatalf("content.json: %v", err)
	}
	iface := sheets[0].RootTopic.Children.Attached[0]
	if iface.Children == nil || len(iface.Children.Attached) != 3 || iface.Children.Attached[0].Title != "正向" {
		t.Fatalf("interface children = %+v", iface.Children)
	}
	if iface.Notes == nil || !strings.Contains(iface.Notes.Plain.Content, "这是个什么接口") {
		t.Fatalf("interface notes should carry the 接口前提 block, got %+v", iface.Notes)
	}
	c := findTopic(sheets[0].RootTopic.Children.Attached, "TC_convert_user_0e0c_101 ")
	if c == nil || c.Children == nil {
		t.Fatal("case 101 missing")
	}
	titles := make([]string, 0, len(c.Children.Attached))
	for _, k := range c.Children.Attached {
		titles = append(titles, k.Title)
	}
	joined := strings.Join(titles, "|")
	if !strings.Contains(joined, "**类型**: 正向") || !strings.Contains(joined, "**步骤**:") {
		t.Fatalf("raw tree titles = %v", titles)
	}
	// 正文只认缩进：顶格的编号条目与字段行是同级节点，列表标记剥掉。
	if findTopic(c.Children.Attached, "入参{sub_website_id=0}") == nil || findTopic(c.Children.Attached, "1. ") != nil {
		t.Fatalf("numbered items should be siblings without markers: %v", titles)
	}
	if c.Notes != nil {
		t.Fatal("aacw case must not carry notes")
	}
}

func TestXMindBodyTreeIndentAndFence(t *testing.T) {
	tree := xmindBodyTree("- 入参：\n  - a=1\n    - 子项\n  - b=2\n```json\n{\"k\": 1}\n```\n- 预期：ok")
	if len(tree) != 3 || tree[0].Title != "入参：" || len(tree[0].Children) != 2 || tree[0].Children[0].Children[0].Title != "子项" {
		t.Fatalf("tree = %+v", tree)
	}
	if !strings.HasPrefix(tree[1].Title, "```json") || !strings.Contains(tree[1].Title, "\"k\": 1") {
		t.Fatalf("fence node = %q", tree[1].Title)
	}
}
