package userprofile

import (
	"slices"
	"testing"
)

func TestDedupeNonEmptyStrings(t *testing.T) {
	t.Parallel()
	in := []string{" a ", "b", "a", "", "b", " c"}
	got := dedupeNonEmptyStrings(in)
	want := []string{"a", "b", "c"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	if dedupeNonEmptyStrings(nil) != nil {
		t.Fatal("nil in nil out")
	}
	if len(dedupeNonEmptyStrings([]string{"", "  "})) != 0 {
		t.Fatal("all empty -> empty")
	}
}

func TestLastResolvedRoleID(t *testing.T) {
	t.Parallel()
	if got := lastResolvedRoleID([]string{"a", "b"}); got != "b" {
		t.Fatalf("last resolved role = %q, want b", got)
	}
	if got := lastResolvedRoleID([]string{" a ", "b", "b", " "}); got != "b" {
		t.Fatalf("last non-empty unique role = %q, want b", got)
	}
	if got := lastResolvedRoleID(nil); got != "" {
		t.Fatalf("empty role resolution = %q, want empty for clear", got)
	}
}
