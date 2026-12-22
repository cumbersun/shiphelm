package logic

import (
	"net/url"
	"testing"
)

func TestLarkDocumentID(t *testing.T) {
	cases := map[string]string{
		"https://example.larksuite.com/docx/doxcnABC123": "doxcnABC123",
		"https://feishu.cn/wiki/wikiABC":                 "wikiABC",
	}
	for raw, want := range cases {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := larkDocumentID(u); got != want {
			t.Fatalf("larkDocumentID(%q)=%q, want %q", raw, got, want)
		}
	}
}
