package contextsearch

import (
	"slices"
	"testing"
)

func TestExactQueryClassifiesStructuredIdentifiers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  string
	}{
		{name: "unique marker", query: "MCPPROD_20260901_P02_DOCX_001_MIDDLE", want: "mcpprod_20260901_p02_docx_001_middle"},
		{name: "full filename", query: "MCPPROD_20260901_P02_DOCX_001.docx", want: "mcpprod_20260901_p02_docx_001.docx"},
		{name: "uuid", query: "ea77c30d-1621-40b8-9a41-1432e81c89a8", want: "ea77c30d-1621-40b8-9a41-1432e81c89a8"},
		{name: "quoted phrase", query: `"Release Candidate 42"`, want: "release candidate 42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, hard := ExactQuery(tt.query)
			if !hard {
				t.Fatalf("ExactQuery(%q) hard = false, want true", tt.query)
			}
			if got != tt.want {
				t.Fatalf("ExactQuery(%q) = %q, want %q", tt.query, got, tt.want)
			}
		})
	}
}

func TestExactQueryKeepsNaturalLanguageInRecallMode(t *testing.T) {
	t.Parallel()

	if got, hard := ExactQuery("评论附件为什么没有被解析"); hard || got != "" {
		t.Fatalf("ExactQuery(natural language) = (%q, %v), want empty, false", got, hard)
	}
}

func TestExactTermsExtractsStableIdentifiers(t *testing.T) {
	t.Parallel()

	terms := ExactTerms(
		"MCPPROD_20260901_P02_DOCX_001.docx",
		"正文中的 MCPPROD_20260901_P02_DOCX_001_MIDDLE 应当精确命中。",
	)
	for _, want := range []string{
		"mcpprod_20260901_p02_docx_001.docx",
		"mcpprod_20260901_p02_docx_001_middle",
	} {
		if !slices.Contains(terms, want) {
			t.Fatalf("ExactTerms() = %#v, missing %q", terms, want)
		}
	}
}
