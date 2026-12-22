package review

import "testing"

func TestParseLarkURL(t *testing.T) {
	cases := []struct {
		raw     string
		ok      bool
		objType string
		token   string
		prd     bool
	}{
		{"https://gtglobal.jp.larksuite.com/docx/PtLRdHPgeoTcfhxtxqgjv1Hqpoh", true, QualityLarkObjDocx, "PtLRdHPgeoTcfhxtxqgjv1Hqpoh", false},
		{"https://gtglobal.jp.larksuite.com/wiki/FwJAwQ6uFi9RNekMcxPj8Wf5pfb", true, QualityLarkObjWiki, "FwJAwQ6uFi9RNekMcxPj8Wf5pfb", false},
		{"https://example.feishu.cn/sheets/shtcnXXX?codrive_role=prd", true, QualityLarkObjSheet, "shtcnXXX", true},
		{"https://example.feishu.cn/base/bascnYYY", true, QualityLarkObjBitable, "bascnYYY", false},
		{"https://example.com/docx/abc", false, "", "", false},
		{"not-a-url", false, "", "", false},
	}
	for _, tc := range cases {
		got, ok := ParseLarkURL(tc.raw)
		if ok != tc.ok {
			t.Fatalf("%q ok=%v want %v", tc.raw, ok, tc.ok)
		}
		if !ok {
			continue
		}
		if got.ObjType != tc.objType || got.Token != tc.token || got.ExplicitPrdMark != tc.prd {
			t.Fatalf("%q got %#v", tc.raw, got)
		}
	}
}

func TestBuildLarkLocateURL(t *testing.T) {
	got := BuildLarkLocateURL("https://x.larksuite.com/docx/abc#old", "block-1")
	want := "https://x.larksuite.com/docx/abc#block-1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestLarkFormatHelpers(t *testing.T) {
	if !IsLarkQualityFormat("lark_docx") {
		t.Fatal("expected lark format")
	}
	if LarkObjTypeFromFormat("lark_docx") != QualityLarkObjDocx {
		t.Fatal("obj type mismatch")
	}
	if QualityFormatForLarkObjType(QualityLarkObjDocx) != "lark_docx" {
		t.Fatal("format mismatch")
	}
	if QualityFormatForLarkObjType(QualityLarkObjWiki) != "lark_wiki" {
		t.Fatal("wiki must map to lark_wiki format")
	}
	if QualityFormatForLarkObjType("docs") != "" {
		t.Fatal("legacy docs must remain unresolved")
	}
}
