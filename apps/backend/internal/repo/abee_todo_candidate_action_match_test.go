package repo

import (
	"testing"
	"time"
)

func TestTodoSharedQuoteMatchesOnlyUniqueExecutionIdentity(t *testing.T) {
	due := time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC)
	one := AbeeTodoItem{AssigneeOpenID: "ou_one", DueDate: "2026-11-05", DueAt: &due}
	two := one
	two.AssigneeOpenID = "ou_two"
	entries := []AbeeTodoCandidateReceipt{
		{SourceVersion: "v1", EvidenceQuote: "先补说明，再列核对点", ItemKey: "first", MatchItem: &one},
		{SourceVersion: "v1", EvidenceQuote: "先补说明，再列核对点", ItemKey: "second", MatchItem: &two},
	}
	got, err := MatchAbeeTodoCandidateReceipt(entries, "v1", "先补说明，再列核对点", two)
	if err != nil || got != "second" {
		t.Fatalf("multi-action receipt lost: %q %v", got, err)
	}
	entries[1].MatchItem = &one
	if _, err = MatchAbeeTodoCandidateReceipt(entries, "v1", "先补说明，再列核对点", one); err == nil {
		t.Fatal("same owner/deadline ambiguous actions were guessed")
	}
	entries[1].MatchItem = &two
	for _, change := range []string{"version", "quote", "owner", "deadline", "object"} {
		t.Run(change, func(t *testing.T) {
			want := two
			v, q := "v1", "先补说明，再列核对点"
			switch change {
			case "version":
				v = "v2"
			case "quote":
				q = "其他原文"
			case "owner":
				want.AssigneeOpenID = "ou_new"
			case "deadline":
				want.DueAt = nil
			case "object":
				want.ObjectID = "new"
			}
			if _, e := MatchAbeeTodoCandidateReceipt(entries, v, q, want); e == nil {
				t.Fatal("changed execution identity accepted")
			}
		})
	}
	entries[1].MatchItem = nil
	if _, err = MatchAbeeTodoCandidateReceipt(entries, "v1", "先补说明，再列核对点", two); err == nil {
		t.Fatal("missing durable action was guessed")
	}
}
