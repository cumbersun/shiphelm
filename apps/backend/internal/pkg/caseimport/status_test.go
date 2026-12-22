package caseimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const statusDoc = `# 示例需求 - 测试用例

## M01 模块一

### 子模块

#### TC_M01_001: [正常] 第一条
**用例编号**: TC_M01_001
**优先级**: P1
**前置条件**: 已登录
**测试步骤**:
1. 打开页面

**预期结果**:
1. 页面打开

---

#### TC_M01_002: [异常] 第二条
**用例状态**: ❌ 不通过
**用例编号**: TC_M01_002
**优先级**: P1
**测试步骤**:
1. 输入错误密码

**预期结果**:
1. 提示密码错误

---

#### TC_M01_003: 第三条
**类型**: 正向
**优先级**: P2
**测试步骤**:
1. 点击提交

**预期结果**:
1. 提交成功
`

func statusOf(t *testing.T, kind Kind, text string) map[string]string {
	t.Helper()
	set, err := Parse(kind, []byte(text))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out := map[string]string{}
	WalkIDs(set, nil, func(_, _ string, c *Case) { out[c.ExternalID] = CaseStatusName(c.CustomFields[CaseStatusField]) })
	return out
}

func TestCaseStatusName(t *testing.T) {
	cases := map[string]string{
		"✅ 通过":    "通过",
		"通过":      "通过",
		"❌ 不通过":   "不通过",
		"⏸️ 挂起":   "挂起",
		"⏸ 挂起":    "挂起", // 不带变体选择符的图标
		"🔵 状态1":   "状态1",
		"  ❓ 存疑 ": "存疑",
		"通过了":     "",
		"待定":      "",
		"":        "",
	}
	for in, want := range cases {
		if got := CaseStatusName(in); got != want {
			t.Errorf("CaseStatusName(%q) = %q, want %q", in, got, want)
		}
	}
}

// 没标状态的用例写上「通过」：有「类型」行的紧跟其后，没有的落在正文首行；已标的不动；其余内容一个字节不改。
func TestMarkUnmarkedCases(t *testing.T) {
	marked, ids, err := MarkUnmarkedCases(KindCaseDesign, statusDoc, CaseStatusPassed)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if strings.Join(ids, ",") != "TC_M01_001,TC_M01_003" {
		t.Fatalf("marked ids = %v", ids)
	}
	if !strings.Contains(marked, "#### TC_M01_001: [正常] 第一条\n**用例状态**: ✅ 通过\n**用例编号**: TC_M01_001\n") {
		t.Fatalf("case without a type line should get the status as its first body line:\n%s", marked)
	}
	if !strings.Contains(marked, "#### TC_M01_003: 第三条\n**类型**: 正向\n**用例状态**: ✅ 通过\n**优先级**: P2\n") {
		t.Fatalf("status should follow the type line:\n%s", marked)
	}
	if !strings.Contains(marked, "#### TC_M01_002: [异常] 第二条\n**用例状态**: ❌ 不通过\n**用例编号**: TC_M01_002\n") {
		t.Fatalf("already marked case must stay untouched:\n%s", marked)
	}
	got := statusOf(t, KindCaseDesign, marked)
	if got["TC_M01_001"] != "通过" || got["TC_M01_002"] != "不通过" || got["TC_M01_003"] != "通过" {
		t.Fatalf("statuses after mark = %v", got)
	}
	// 去掉新增的两行就是原文
	var kept []string
	for _, line := range strings.Split(marked, "\n") {
		if line != "**用例状态**: ✅ 通过" {
			kept = append(kept, line)
		}
	}
	if strings.Join(kept, "\n") != statusDoc {
		t.Fatalf("marking changed something besides the inserted lines")
	}
	// 再标一次：没有可标的，正文不变
	again, ids2, err := MarkUnmarkedCases(KindCaseDesign, marked, CaseStatusPassed)
	if err != nil || len(ids2) != 0 || again != marked {
		t.Fatalf("second mark: ids=%v err=%v changed=%v", ids2, err, again != marked)
	}
}

// 认不出的状态值在界面上算「未标」：换成通过，旧的状态行不留。代码围栏里的字段行不参与落位。
func TestMarkUnmarkedCasesUnknownStatusAndFence(t *testing.T) {
	doc := strings.Join([]string{
		"# 需求 - 测试用例", "", "## M01 模块", "",
		"#### TC_M01_001: 带围栏",
		"**用例状态**: 待定",
		"**优先级**: P1",
		"**测试步骤**:",
		"1. 执行脚本",
		"```",
		"**类型**: 这是代码里的字",
		"```",
		"",
		"**预期结果**:",
		"1. 成功",
		"",
	}, "\r\n")
	marked, ids, err := MarkUnmarkedCases(KindCaseDesign, doc, CaseStatusPassed)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if len(ids) != 1 || ids[0] != "TC_M01_001" {
		t.Fatalf("ids = %v", ids)
	}
	if strings.Contains(marked, "待定") {
		t.Fatalf("the unrecognised status line should be replaced:\n%s", marked)
	}
	if !strings.Contains(marked, "#### TC_M01_001: 带围栏\n**用例状态**: ✅ 通过\n**优先级**: P1\n") {
		t.Fatalf("status should land on the first body line, not after the fenced line:\n%s", marked)
	}
	if strings.Count(marked, "用例状态") != 1 {
		t.Fatalf("exactly one status line expected:\n%s", marked)
	}
}

// 字段写成「- 键：值」的正文，状态行也用短横形态。
func TestWriteStatusLineDashForm(t *testing.T) {
	body := []string{"- 类型：正向", "- 优先级：P1", "- 步骤：", "  1. 请求接口"}
	got := writeStatusLine(body, "✅", "通过")
	want := []string{"- 类型：正向", "- 用例状态：✅ 通过", "- 优先级：P1", "- 步骤：", "  1. 请求接口"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("dash form = %q", got)
	}
	// 正文只有空行：状态行落在最前，按粗体形态
	if got := writeStatusLine([]string{"", ""}, "✅", "通过"); strings.Join(got, "\n") != "**用例状态**: ✅ 通过\n\n" {
		t.Fatalf("blank body = %q", got)
	}
}

// 真实样本：标完后每条用例都是「通过」，条数不变，再标一次不动。
func TestMarkUnmarkedCasesOnSamples(t *testing.T) {
	for name, kind := range map[string]Kind{"case_design_ui.md": KindCaseDesign, "aacw_api.md": KindAacw} {
		raw, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		before := statusOf(t, kind, string(raw))
		marked, ids, err := MarkUnmarkedCases(kind, string(raw), CaseStatusPassed)
		if err != nil {
			t.Fatalf("%s: mark: %v", name, err)
		}
		after := statusOf(t, kind, marked)
		if len(after) != len(before) || len(ids) != len(before) {
			t.Fatalf("%s: cases before=%d after=%d marked=%d", name, len(before), len(after), len(ids))
		}
		for id, status := range after {
			if status != "通过" {
				t.Fatalf("%s: %s status = %q", name, id, status)
			}
		}
		if !OnlyMissingStatusMarks(string(raw), marked) {
			t.Fatalf("%s: the original should differ from the marked text only by missing status marks", name)
		}
		if again, ids2, err := MarkUnmarkedCases(kind, marked, CaseStatusPassed); err != nil || len(ids2) != 0 || again != marked {
			t.Fatalf("%s: second mark changed the text (ids=%v err=%v)", name, ids2, err)
		}
	}
}

// 重推的正文与当前版本相比「只少了一些状态标记」才算同内容：多了标记、标记不同、别处有改动都不算。
func TestOnlyMissingStatusMarks(t *testing.T) {
	marked, _, err := MarkUnmarkedCases(KindCaseDesign, statusDoc, CaseStatusPassed)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if !OnlyMissingStatusMarks(statusDoc, marked) {
		t.Fatalf("original vs marked should count as the same content")
	}
	// 原文连原有的「不通过」也没带：仍然只是少了标记
	noMarks := strings.Replace(statusDoc, "**用例状态**: ❌ 不通过\n", "", 1)
	if !OnlyMissingStatusMarks(noMarks, marked) {
		t.Fatalf("pushed text without any status line should count as the same content")
	}
	// 换行风格和空行数量不同不影响判断
	crlf := strings.ReplaceAll(strings.ReplaceAll(noMarks, "\n\n", "\n\n\n"), "\n", "\r\n")
	if !OnlyMissingStatusMarks(crlf, marked) {
		t.Fatalf("line endings and blank lines should not matter")
	}
	if OnlyMissingStatusMarks(marked, marked) {
		t.Fatalf("identical texts have nothing missing")
	}
	if OnlyMissingStatusMarks(marked, statusDoc) {
		t.Fatalf("pushed text with more marks than the current version is a real change")
	}
	if OnlyMissingStatusMarks(strings.Replace(statusDoc, "❌ 不通过", "❓ 存疑", 1), marked) {
		t.Fatalf("a different status value is a real change")
	}
	if OnlyMissingStatusMarks(strings.Replace(statusDoc, "1. 点击提交", "1. 点击保存", 1), marked) {
		t.Fatalf("an edited step is a real change")
	}
	if OnlyMissingStatusMarks(strings.Replace(statusDoc, "#### TC_M01_003: 第三条", "#### TC_M01_003: 改过标题", 1), marked) {
		t.Fatalf("an edited title is a real change")
	}
}
