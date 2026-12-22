package caseimport

import "testing"

// 纯文档（认不出用例格式的 md）：解析只取集合名——第一个一级标题，代码块里的不算；不出分组和用例。
func TestParsePlainTakesFirstTitleOnly(t *testing.T) {
	input := []byte("```\n# 代码块里的不算\n```\n\n前言\n\n# 执行契约（用例清单）\n\n## WEB-HOT-001 关注流默认展示\n- 优先级：P0\n\n# 第二个一级标题\n")
	set, err := Parse(KindPlain, input)
	if err != nil {
		t.Fatalf("Parse(plain) err = %v", err)
	}
	if set.Kind != KindPlain || set.Name != "执行契约（用例清单）" || len(set.Groups) != 0 || len(set.Warnings) != 0 {
		t.Fatalf("set = %+v", set)
	}
	set, err = Parse(KindPlain, []byte("没有标题的一段话"))
	if err != nil || set.Name != "" || len(set.Groups) != 0 {
		t.Fatalf("no title: set = %+v err = %v", set, err)
	}
}

// 识别结果里不会出现纯文档：认不出就返回认不出，要不要按纯文档存由调用方决定。纯文档也不支持脑图编辑和 XMind 导出。
func TestPlainIsNeverDetectedNorEditable(t *testing.T) {
	if kind, ok := Detect([]byte("# 会议纪要\n\n## 结论\n- 先上 Web\n"), ""); ok || kind == KindPlain {
		t.Fatalf("Detect = %q %v, want not recognized", kind, ok)
	}
	if EditSupported(KindPlain) || XMindSupported(KindPlain) {
		t.Fatal("plain should support neither mind-map editing nor XMind export")
	}
}
