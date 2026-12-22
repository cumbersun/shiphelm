package logic

import "testing"

func TestNormalizeCombineLogic(t *testing.T) {
	got, err := normalizeCombineLogic("")
	if err != nil || got != "AND" {
		t.Fatalf("empty => (%q, %v), want AND", got, err)
	}
	got, err = normalizeCombineLogic(" or ")
	if err != nil || got != "OR" {
		t.Fatalf("or => (%q, %v), want OR", got, err)
	}
	if _, err := normalizeCombineLogic("XOR"); err == nil {
		t.Fatal("expected error for XOR")
	}
}

func TestNextQuickFilterDuplicateName(t *testing.T) {
	if got := nextQuickFilterDuplicateName("进行中", nil); got != "进行中副本" {
		t.Fatalf("got %q, want 进行中副本", got)
	}
	existing := []string{"进行中", "进行中副本"}
	if got := nextQuickFilterDuplicateName("进行中", existing); got != "进行中副本副本" {
		t.Fatalf("got %q, want 进行中副本副本", got)
	}
	existing = append(existing, "进行中副本副本")
	if got := nextQuickFilterDuplicateName("进行中副本", existing); got != "进行中副本副本副本" {
		t.Fatalf("got %q, want 进行中副本副本副本", got)
	}
}
