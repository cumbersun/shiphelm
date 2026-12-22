package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestAbeeTodoSourceEditDescriptionRendersNativeHTMLAsText(t *testing.T) {
	evidence := AbeeTodoEvidence{parts: map[string][]string{"om_edit": {`<p>附件索引</p><p>仅<strong>截图</strong>，CSV 不在范围；A &amp; B。</p><p>参见<a href="https://example.com/spec">原规格</a><br>保留第二行</p>`}}}
	got := sourceEditDescription(evidence, larkopenapi.ChatMessage{MessageID: "om_edit"}, "来源引用：REQ-1")
	for _, want := range []string{"来源引用：REQ-1\n范围与要求：附件索引\n仅截图", "CSV 不在范围", "A & B", "https://example.com/spec", "保留第二行"} {
		if !strings.Contains(got, want) {
			t.Errorf("description lost source text or link %q: %s", want, got)
		}
	}
	for _, markup := range []string{"&lt;p", "&lt;strong", "&lt;a", "&lt;br"} {
		if strings.Contains(got, markup) {
			t.Errorf("native markup leaked into plain Task description: %s", got)
		}
	}
}

func TestAbeeTodoSourceEditDescriptionKeepsPlainTechnicalNotation(t *testing.T) {
	text := "检查 a < b 与 <value> 占位符，保留原范围。"
	evidence := AbeeTodoEvidence{parts: map[string][]string{"om_plain": {text}}}
	got := sourceEditDescription(evidence, larkopenapi.ChatMessage{MessageID: "om_plain"}, "")
	if got != "范围与要求："+abeeDailyFactText(text) {
		t.Fatalf("plain technical source changed: %s", got)
	}
}

func TestAbeeTodoSourceDescriptionPreservesParagraphsAndVisibleLinks(t *testing.T) {
	input := `<div><p>范围</p><ul><li>截图</li><li>CSV</li></ul><p><a href="https://example.com">https://example.com</a></p><script>hidden()</script><style>.hidden{}</style></div>`
	got := abeeTodoSourceDescriptionText(input)
	if got != "范围\n截图\nCSV\nhttps://example.com" {
		t.Fatalf("unexpected display text: %q", got)
	}
}
