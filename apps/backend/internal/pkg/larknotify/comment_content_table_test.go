package larknotify

import (
	"strings"
	"testing"
)

func TestBuildCommentContentElements_ReturnsMarkdownOnlyWhenNoTable(t *testing.T) {
	elements := buildCommentContentElements("普通文本\n第二行", 500)
	if len(elements) != 1 {
		t.Fatalf("expected one markdown element, got %d", len(elements))
	}
}

func TestBuildCommentContentElements_ConvertsTableToCardTable(t *testing.T) {
	elements := buildCommentContentElements("| 1 | 2 | 3 |\n| 12 | 33 | 33 |", 500)
	if len(elements) != 1 {
		t.Fatalf("expected one table element, got %d", len(elements))
	}
	raw := string(elements[0])
	for _, needle := range []string{`"tag":"table"`, `"display_name":"1"`, `"display_name":"2"`, `"display_name":"3"`, `"c1":"12"`, `"c2":"33"`, `"c3":"33"`} {
		if !strings.Contains(raw, needle) {
			t.Fatalf("missing %s in table json: %s", needle, raw)
		}
	}
}

func TestBuildCommentContentElements_MixedTextAndTable(t *testing.T) {
	raw := "前文\n| A | B |\n|---|---|\n| 1 | 2 |\n后文"
	elements := buildCommentContentElements(raw, 500)
	if len(elements) != 3 {
		t.Fatalf("expected 3 elements(text/table/text), got %d", len(elements))
	}
	middle := string(elements[1])
	for _, needle := range []string{`"tag":"table"`, `"display_name":"A"`, `"display_name":"B"`, `"c1":"1"`, `"c2":"2"`} {
		if !strings.Contains(middle, needle) {
			t.Fatalf("missing %s in table json: %s", needle, middle)
		}
	}
}
