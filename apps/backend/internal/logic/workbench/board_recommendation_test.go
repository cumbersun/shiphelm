package workbench

import (
	"gateai_aicp/apps/backend/internal/taskprogress"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"testing"
)

func TestBoardRecommendationRanksGroupsAndKeepsUnrankedCardOrder(t *testing.T) {
	response := &BoardResponse{Columns: []BoardColumnDTO{{Status: BoardPending, Groups: []BoardGroupDTO{
		{RequirementID: "group-a", Cards: []BoardCardDTO{{ID: "task-a", Kind: "task"}, {ID: "bug:b", Kind: "bug", Bug: &BoardBugDTO{ID: "b"}}, {ID: "task-c", Kind: "task"}, {ID: "bug:watch", Kind: "bug", Bug: &BoardBugDTO{ID: "watch"}}}},
		{RequirementID: "group-b", Cards: []BoardCardDTO{{ID: "task-z", Kind: "task"}}},
	}}}}
	progress := map[string]*taskprogress.BugProgressView{"watch": {Result: bugv1.Result{CalculationState: "VALID", ActionRequired: true, ActionText: "立即修复", Urgency: "RED"}}}
	executors := map[string][]BoardAssigneeDTO{"bug:b": {{ID: "b"}, {ID: "self"}, {ID: "a"}, {ID: "c"}, {ID: "a"}}, "bug:watch": {{ID: "other"}}}
	ranks := taskprogress.Recommendation{Version: "rank-v1", Ranks: map[string]int{"task:task-z": 1, "bug:b": 2}}
	applyBoardRecommendations(response, "self", ranks, progress, executors)
	groups := response.Columns[0].Groups
	if groups[0].RequirementID != "group-b" || groups[1].RequirementID != "group-a" {
		t.Fatal("groups must follow their best recommendation rank")
	}
	for i, id := range []string{"bug:b", "task-a", "task-c", "bug:watch"} {
		if groups[1].Cards[i].ID != id || *groups[1].Cards[i].DisplayOrder != i {
			t.Fatalf("cards=%+v", groups[1].Cards)
		}
	}
	watch := groups[1].Cards[3]
	if watch.RecommendationRank != nil || watch.BugProgress == nil || watch.BugProgress.ActionText != "立即修复" {
		t.Fatalf("non-assignee action suppressed or ranked: %+v", watch)
	}
	bug := groups[1].Cards[0]
	if len(bug.Assignees) != 4 || bug.Assignees[0].ID != "self" || bug.Assignees[1].ID != "a" {
		t.Fatalf("executor identities=%+v", bug.Assignees)
	}
	if len(groups[1].Cards[1].Assignees) != 0 {
		t.Fatal("watchers must not fill executor avatars")
	}
	version := response.BoardVersion
	response.GeneratedAt = "later"
	if boardRecommendationVersion(response) != version {
		t.Fatal("generation time changed board version")
	}
	response.Columns[0].Groups[1].Cards[3].BugProgress.ActionText = "新动作"
	if boardRecommendationVersion(response) == version {
		t.Fatal("changed result missing from board version")
	}
}

func TestBoardRecommendedPaginationKeepsSnapshotAndGroupOrder(t *testing.T) {
	response := &BoardResponse{BoardVersion: "board", RecommendationVersion: "recommendation", Columns: []BoardColumnDTO{{Status: BoardPending, Count: 3, Groups: []BoardGroupDTO{
		{RequirementID: "g", Cards: []BoardCardDTO{{ID: "one"}, {ID: "two"}, {ID: "three"}}},
	}}}}
	first, err := recommendedColumnPage(response, BoardPending, "", 1, "all")
	if err != nil || !first.Column.HasMore || first.Column.Groups[0].Cards[0].ID != "one" {
		t.Fatalf("page=%+v err=%v", first, err)
	}
	second, err := recommendedColumnPage(response, BoardPending, first.Column.NextCursor, 1, "all")
	if err != nil || second.Column.Groups[0].RequirementID != "g" || second.Column.Groups[0].Cards[0].ID != "two" {
		t.Fatalf("page=%+v err=%v", second, err)
	}
	response.RecommendationVersion = "new"
	if _, err := recommendedColumnPage(response, BoardPending, first.Column.NextCursor, 1, "all"); err != ErrBoardSnapshotStale {
		t.Fatalf("stale err=%v", err)
	}
	if _, err := recommendedColumnPage(response, BoardPending, "legacy", 1, "all"); err != ErrBoardSnapshotStale {
		t.Fatalf("legacy err=%v", err)
	}
}

func TestBoardRecommendationGroupMinimumRankAndRefresh(t *testing.T) {
	card := func(id string) BoardCardDTO { return BoardCardDTO{ID: id, Kind: "task"} }
	response := &BoardResponse{Columns: []BoardColumnDTO{
		{Status: BoardPending, Count: 6, Groups: []BoardGroupDTO{
			{RequirementID: "unranked-first", Cards: []BoardCardDTO{card("u1")}},
			{RequirementID: "b", Cards: []BoardCardDTO{card("b3"), card("b2")}},
			{RequirementID: "unranked-second", Cards: []BoardCardDTO{card("u2")}},
			{RequirementID: "a", Cards: []BoardCardDTO{card("a10"), card("a1")}},
		}},
		{Status: BoardInProgress, Groups: []BoardGroupDTO{
			{RequirementID: "other-column", Cards: []BoardCardDTO{card("c4")}},
		}},
	}}
	recommendation := taskprogress.Recommendation{Version: "v1", Ranks: map[string]int{
		"task:a1": 1, "task:a10": 10, "task:b2": 2, "task:b3": 3, "task:c4": 4,
	}}
	applyBoardRecommendations(response, "self", recommendation, nil, nil)
	assertGroups := func(want []string) {
		t.Helper()
		for i, id := range want {
			group := response.Columns[0].Groups[i]
			if group.RequirementID != id || group.DisplayOrder == nil || *group.DisplayOrder != i {
				t.Fatalf("group[%d]=%+v, want %s at display order %d", i, group, id, i)
			}
		}
		if response.Columns[1].Groups[0].Cards[0].ID != "c4" {
			t.Fatal("ranking moved a card across status columns")
		}
	}
	assertGroups([]string{"a", "b", "unranked-first", "unranked-second"})
	if response.Columns[0].Groups[0].Cards[0].ID != "a1" {
		t.Fatal("rank 1 must lead its group even when the group also contains rank 10")
	}
	first, err := recommendedColumnPage(response, BoardPending, "", 2, "all")
	if err != nil || first.Column.Groups[0].RequirementID != "a" {
		t.Fatalf("first page must contain the highest ranked group: %+v, %v", first, err)
	}
	second, err := recommendedColumnPage(response, BoardPending, first.Column.NextCursor, 2, "all")
	if err != nil || second.Column.Groups[0].RequirementID != "b" || *second.Column.Groups[0].DisplayOrder != 1 {
		t.Fatalf("second page must preserve final group order: %+v, %v", second, err)
	}
	version := response.BoardVersion
	recommendation.Version = "v2"
	delete(recommendation.Ranks, "task:a1")
	applyBoardRecommendations(response, "self", recommendation, nil, nil)
	assertGroups([]string{"b", "a", "unranked-first", "unranked-second"})
	if response.BoardVersion == version {
		t.Fatal("changed group order must invalidate the board snapshot")
	}
	if _, err := recommendedColumnPage(response, BoardPending, first.Column.NextCursor, 2, "all"); err != ErrBoardSnapshotStale {
		t.Fatalf("old group-order cursor must be rejected: %v", err)
	}
}
