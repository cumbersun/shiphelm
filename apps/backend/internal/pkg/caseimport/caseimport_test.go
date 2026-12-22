package caseimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readSample 读取 testdata 下的样本文件，失败即中止测试。
func readSample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("读取样本 %s 失败: %v", name, err)
	}
	return b
}

// collectCases 深度优先收集分组树下的全部用例。
func collectCases(groups []*Group) []Case {
	var out []Case
	for _, g := range groups {
		out = append(out, g.Cases...)
		out = append(out, collectCases(g.Children)...)
	}
	return out
}

// findGroup 深度优先按组名查找分组。
func findGroup(groups []*Group, name string) *Group {
	for _, g := range groups {
		if g.Name == name {
			return g
		}
		if hit := findGroup(g.Children, name); hit != nil {
			return hit
		}
	}
	return nil
}

// findCaseByID 按 ExternalID 查找用例。
func findCaseByID(cases []Case, id string) *Case {
	for i := range cases {
		if cases[i].ExternalID == id {
			return &cases[i]
		}
	}
	return nil
}

// findCaseByTitle 按标题精确查找用例。
func findCaseByTitle(cases []Case, title string) *Case {
	for i := range cases {
		if cases[i].Title == title {
			return &cases[i]
		}
	}
	return nil
}

// mustParse 解析样本并要求无错误。
func mustParse(t *testing.T, kind Kind, sample string) *Set {
	t.Helper()
	set, err := Parse(kind, readSample(t, sample))
	if err != nil {
		t.Fatalf("Parse(%s, %s) 出错: %v", kind, sample, err)
	}
	if set == nil {
		t.Fatalf("Parse(%s, %s) 返回空 Set", kind, sample)
	}
	if set.Kind != kind {
		t.Fatalf("Set.Kind = %s, 期望 %s", set.Kind, kind)
	}
	return set
}

func TestDetect(t *testing.T) {
	tests := []struct {
		sample string
		hint   string
		want   Kind
	}{
		{"case_design_ui.md", "case_design_ui.md", KindCaseDesign},
		{"aacw_api.md", "aacw_api.md", KindAacw},
		{"seven_level.md", "", KindSevenLevel},
		{"multica_soc.md", "", KindMultica},
		{"atk_native.md", "", KindAtk},
		{"meegle_tree.json", "", KindMeegleTree},
		{"qcinfra_ui_cases.json", "MM-交易闪兑优化需求_机器人调试1019001-ui-20261019151219-01ef", KindQcInfra},
		{"qcinfra_api_cases.json", "MM-交易闪兑优化需求_机器人调试1019002-api-20261019151327-d172", KindQcInfra},
	}
	for _, tt := range tests {
		t.Run(tt.sample, func(t *testing.T) {
			got, ok := Detect(readSample(t, tt.sample), tt.hint)
			if !ok {
				t.Fatalf("Detect(%s) 未识别", tt.sample)
			}
			if got != tt.want {
				t.Fatalf("Detect(%s) = %s, 期望 %s", tt.sample, got, tt.want)
			}
		})
	}

	t.Run("未知输入", func(t *testing.T) {
		if k, ok := Detect([]byte("随便一段既不是 JSON 也不是用例方言的文本"), ""); ok {
			t.Fatalf("期望识别失败, 实得 %s", k)
		}
	})

	t.Run("空输入", func(t *testing.T) {
		if _, ok := Detect(nil, ""); ok {
			t.Fatal("空输入不应被识别")
		}
	})
}

func TestParseUnknownKind(t *testing.T) {
	if _, err := Parse(Kind("nope"), []byte("x")); err == nil {
		t.Fatal("未知类型应返回错误")
	}
}

// Raw 原文块（§21.5）：用例标题之下到下一标题/分隔线的正文原样保留，供文档脑图抽屉展示。
func TestParseKeepsRawBody(t *testing.T) {
	ui := mustParse(t, KindCaseDesign, "case_design_ui.md")
	for _, c := range collectCases(ui.Groups) {
		if strings.TrimSpace(c.Raw) == "" {
			t.Fatalf("case_design 用例 %s 的 Raw 为空", c.ExternalID)
		}
		if strings.HasPrefix(c.Raw, "\n") || strings.HasSuffix(c.Raw, "\n") {
			t.Fatalf("Raw 首尾应去掉空行: %q", c.Raw)
		}
		if !strings.Contains(c.Raw, "预期结果") {
			t.Fatalf("case_design 用例 %s 的 Raw 应含预期结果段: %q", c.ExternalID, c.Raw)
		}
	}
	api := mustParse(t, KindAacw, "aacw_api.md")
	c := findCaseByID(collectCases(api.Groups), "TC_convert_user_0e0c_101")
	if c == nil {
		t.Fatal("缺少用例 TC_convert_user_0e0c_101")
	}
	// 结构化解析保留的机器标记与自定义字段在原文块里也必须原样可见。
	for _, want := range []string{"<!-- A101-envelope -->", "值验证等级"} {
		if !strings.Contains(c.Raw, want) {
			t.Fatalf("aacw Raw 缺少 %q: %q", want, c.Raw)
		}
	}
}
