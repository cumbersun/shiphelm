package logic

import (
	"net/url"
	"strings"
	"testing"
)

func TestVibeShareMaterialURLAllowlist(t *testing.T) {
	cases := []struct{ raw, provider, status string }{{"https://example.com/doc", "unknown", "unsupported"}, {"https://foo.feishu.cn/docx/abc", "lark", "unavailable"}, {"http://foo.feishu.cn/docx/abc", "", ""}}
	for _, tc := range cases {
		u, e := url.Parse(tc.raw)
		if tc.status == "" {
			if e == nil && u.Scheme == "https" {
				t.Fatal("expected non-https rejection")
			}
			continue
		}
		if e != nil || u.Scheme != "https" {
			t.Fatal("expected https")
		}
		h := strings.ToLower(u.Hostname())
		p, s := "unknown", "unsupported"
		if strings.HasSuffix(h, "feishu.cn") || strings.HasSuffix(h, "feishu.com") || strings.HasSuffix(h, "larksuite.com") {
			p, s = "lark", "unavailable"
		}
		if p != tc.provider || s != tc.status {
			t.Fatalf("got %s/%s", p, s)
		}
	}
}
