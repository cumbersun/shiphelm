package logic

import (
	"reflect"
	"testing"
)

func TestListSortParams_NormalizeOrder(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"asc", "asc"},
		{"desc", "desc"},
		{"", "desc"},
		{"ASC", "desc"}, // 大小写敏感，非法回退 desc
		{"bogus", "desc"},
	}
	for _, c := range cases {
		got := ListSortParams{Field: "x", Order: c.in}.NormalizeOrder()
		if got != c.want {
			t.Errorf("NormalizeOrder(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestListSortParams_IsDesc(t *testing.T) {
	empty := ListSortParams{Order: ""}
	if !empty.IsDesc() {
		t.Error("empty order should be desc")
	}
	desc := ListSortParams{Order: "desc"}
	if !desc.IsDesc() {
		t.Error("desc order should be desc")
	}
	asc := ListSortParams{Order: "asc"}
	if asc.IsDesc() {
		t.Error("asc order should not be desc")
	}
}

func TestListFilterParams_MatchPriority(t *testing.T) {
	empty := ListFilterParams{}
	if !empty.MatchPriority("P0") {
		t.Error("empty priorities should match anything")
	}
	f := ListFilterParams{Priorities: []string{"P0", "P1"}}
	if !f.MatchPriority("P0") {
		t.Error("should match P0")
	}
	if !f.MatchPriority("P1") {
		t.Error("should match P1")
	}
	if f.MatchPriority("P2") {
		t.Error("should not match P2")
	}
}

func TestListFilterParams_MatchUpdatedAt(t *testing.T) {
	type tc struct {
		name    string
		from    int64
		to      int64
		value   int64
		matched bool
	}
	cases := []tc{
		{"no filter", 0, 0, 100, true},
		{"only from match", 50, 0, 100, true},
		{"only from not match", 150, 0, 100, false},
		{"only to match", 0, 200, 100, true},
		{"only to not match", 0, 50, 100, false},
		{"range match", 50, 200, 100, true},
		{"range below", 50, 200, 40, false},
		{"range above", 50, 200, 250, false},
		{"from boundary inclusive", 100, 200, 100, true},
		{"to boundary inclusive", 50, 100, 100, true},
	}
	for _, c := range cases {
		f := ListFilterParams{UpdatedAtFrom: c.from, UpdatedAtTo: c.to}
		got := f.MatchUpdatedAt(c.value)
		if got != c.matched {
			t.Errorf("%s: MatchUpdatedAt got %v, want %v", c.name, got, c.matched)
		}
	}
}

func TestParsePriorities(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"P0", []string{"P0"}},
		{"P0,P1", []string{"P0", "P1"}},
		{"P0,P1,P0", []string{"P0", "P1"}}, // 去重
		{"P5,P6", nil},                     // 全非法
		{"P0,P5,P1", []string{"P0", "P1"}}, // 过滤非法
		{" p0 , p1 ", []string{"P0", "P1"}},
	}
	for _, c := range cases {
		got := ParsePriorities(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParsePriorities(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseTimestamp(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"", 0},
		{"abc", 0},
		{"1780300800", 1780300800},
		{" 100 ", 100},
		{"-1", -1},
	}
	for _, c := range cases {
		got := ParseTimestamp(c.in)
		if got != c.want {
			t.Errorf("ParseTimestamp(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestWeightOr(t *testing.T) {
	if got := weightOr(PriorityWeight, "P0", 99); got != 0 {
		t.Errorf("P0 weight got %d, want 0", got)
	}
	if got := weightOr(PriorityWeight, "P99", 99); got != 99 {
		t.Errorf("unknown weight got %d, want 99", got)
	}
}

func TestNormalizeSortField(t *testing.T) {
	allowed := []string{"priority", "status", "updatedAt"}
	cases := []struct {
		in, want string
	}{
		{"", "updatedAt"},
		{"priority", "priority"},
		{"status", "status"},
		{"updatedAt", "updatedAt"},
		{"title", "updatedAt"},    // 非法
		{"bogus", "updatedAt"},   // 非法
		{"PRIORITY", "updatedAt"}, // 大小写敏感
	}
	for _, c := range cases {
		if got := normalizeSortField(c.in, allowed, "updatedAt"); got != c.want {
			t.Errorf("normalizeSortField(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
