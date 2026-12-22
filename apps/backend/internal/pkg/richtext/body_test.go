package richtext

import (
	"strings"
	"testing"
)

func TestNormalizeBody(t *testing.T) {
	for _, tc := range []struct{ format, input, want string }{
		{"markdown", "# 标题\n\n**正文**", "<strong>正文</strong>"},
		{"html", `<p>正文 &amp; 内容<script>alert(1)</script><a href="javascript:alert(1)" onclick="evil()">链接</a></p>`, `<p>正文 &amp; 内容<a>链接</a></p>`},
		{"text", "a < b\n下一行", "a &lt; b<br/>下一行"},
		{"", "历史纯文本", "历史纯文本"},
		{"html", `<a href="https://example.test/a">链接</a>`, `href="https://example.test/a"`},
	} {
		got, err := Normalize(tc.input, tc.format)
		if err != nil || !strings.Contains(got, tc.want) || strings.Contains(got, "onclick") || strings.Contains(got, "javascript:") || strings.Contains(got, "alert(1)") {
			t.Errorf("%s => %q %v", tc.format, got, err)
		}
		if tc.format == "html" {
			again, _ := Normalize(got, "html")
			if again != got {
				t.Errorf("double escaping: %q", again)
			}
		}
	}
	if _, err := Normalize("x", "unknown"); err == nil {
		t.Fatal("unknown format accepted")
	}
}

func TestNormalizeConfiguredImageHostsAndEmptyFormat(t *testing.T) {
	if _, e := Normalize("", "unsupported"); e == nil {
		t.Fatal("empty body bypassed format validation")
	}
	input := `<p>材料<img src="https://images.example.test/a.png" alt="截图" onerror="evil()"><img src="https://untrusted.example.test/a"><img src="javascript:alert(1)"></p>`
	body, e := Normalize(input, "html", Options{AllowedImageHosts: []string{"images.example.test"}})
	if e != nil || !strings.Contains(body, `<img src="https://images.example.test/a.png" alt="截图">`) || strings.Contains(body, "onerror") || strings.Contains(body, "untrusted") || strings.Contains(body, "javascript") {
		t.Fatal(body, e)
	}
	md, e := Normalize("![截图](https://images.example.test/a.png)", "markdown", Options{AllowedImageHosts: []string{"images.example.test"}})
	if e != nil || !strings.Contains(md, "<img") {
		t.Fatal(md, e)
	}
	stripped, _ := Normalize(input, "html")
	if strings.Contains(stripped, "<img") {
		t.Fatal("unconfigured environment trusted images", stripped)
	}
}
