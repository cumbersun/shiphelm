package taskprogress

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestRecommendationSixLevelOrdering(t *testing.T) {
	at := time.Date(2026, 10, 22, 7, 30, 0, 0, time.UTC)
	later := at.Add(time.Hour)
	base := RecommendationCandidate{ObjectType: "task", ObjectID: "task-a", Urgency: "RED", Priority: "P2", DeadlineAt: &at, CreatedAt: at.Add(-24 * time.Hour)}
	for _, tc := range []struct {
		name        string
		left, right func(*RecommendationCandidate)
	}{
		{"online yellow before ordinary red", func(c *RecommendationCandidate) {
			c.ObjectType = "bug"
			c.IsOnline = true
			c.Urgency = "YELLOW"
			c.Priority = "P4"
		}, func(c *RecommendationCandidate) { c.Priority = "P0" }},
		{"red before yellow", func(c *RecommendationCandidate) { c.Priority = "P4" }, func(c *RecommendationCandidate) { c.Urgency = "YELLOW"; c.Priority = "P0" }},
		{"P0 before P1", func(c *RecommendationCandidate) { c.Priority = "P0" }, func(c *RecommendationCandidate) { c.Priority = "P1" }},
		{"P3 before P4", func(c *RecommendationCandidate) { c.Priority = "P3" }, func(c *RecommendationCandidate) { c.Priority = "P4" }},
		{"earlier deadline", func(c *RecommendationCandidate) {}, func(c *RecommendationCandidate) { c.DeadlineAt = &later }},
		{"deadline before missing", func(c *RecommendationCandidate) {}, func(c *RecommendationCandidate) { c.DeadlineAt = nil }},
		{"older creation", func(c *RecommendationCandidate) {}, func(c *RecommendationCandidate) { c.CreatedAt = at }},
		{"task before bug", func(c *RecommendationCandidate) { c.ObjectID = "z" }, func(c *RecommendationCandidate) { c.ObjectType = "bug"; c.ObjectID = "a" }},
		{"raw ID tie", func(c *RecommendationCandidate) { c.ObjectID = "a" }, func(c *RecommendationCandidate) { c.ObjectID = "b" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := base, base
			a.ObjectID = "a"
			b.ObjectID = "b"
			tc.left(&a)
			tc.right(&b)
			got := Recommend("user-1", nil, []RecommendationCandidate{b, a})
			if got.Ranks[a.Key()] != 1 || got.Ranks[b.Key()] != 2 {
				t.Fatalf("ranks=%v", got.Ranks)
			}
		})
	}
	end := TaskRecommendationDeadline(&at)
	if end == nil || !end.Equal(time.Date(2026, 10, 22, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("task day end=%v", end)
	}
	if TaskRecommendationDeadline(nil) != nil {
		t.Fatal("missing deadline must remain missing")
	}
}

func TestRecommendationTopTenStableDedupAndVersions(t *testing.T) {
	input := []RecommendationCandidate{}
	for i := 0; i < 15; i++ {
		input = append(input, RecommendationCandidate{ObjectType: "task", ObjectID: fmt.Sprintf("%02d", i), Urgency: "RED", Priority: "P2", CreatedAt: time.Unix(100, 0)})
	}
	a := Recommend("user-1", []string{"b", "a"}, input)
	if len(a.Ranks) != 10 || a.Ranks["task:09"] != 10 || a.Ranks["task:10"] != 0 {
		t.Fatalf("ranks=%v", a.Ranks)
	}
	slices.Reverse(input)
	input = append(input, input[0])
	b := Recommend("user-1", []string{"a", "b"}, input)
	if a.Version != b.Version {
		t.Fatal("query order or duplicates changed version")
	}
	if a.Version == Recommend("user-2", []string{"a", "b"}, input).Version {
		t.Fatal("user missing from version")
	}
	if a.Version == Recommend("user-1", []string{"c"}, input).Version {
		t.Fatal("scope missing from version")
	}
	input = slices.DeleteFunc(input, func(c RecommendationCandidate) bool { return c.ObjectID == "00" })
	if got := Recommend("user-1", nil, input); got.Ranks["task:10"] != 10 {
		t.Fatalf("11th did not fill vacancy: %v", got.Ranks)
	}
	invalid := RecommendationCandidate{ObjectType: "bug", ObjectID: "bad", Urgency: "GREEN", Priority: "P0", CreatedAt: time.Unix(100, 0)}
	if got := Recommend("user-1", nil, []RecommendationCandidate{invalid}); len(got.Ranks) != 0 {
		t.Fatal("contradictory action entered ranking")
	}
	invalid.Urgency = "RED"
	invalid.Priority = "bad"
	if got := Recommend("user-1", nil, []RecommendationCandidate{invalid}); len(got.Ranks) != 0 {
		t.Fatal("invalid explicit priority defaulted")
	}
}
