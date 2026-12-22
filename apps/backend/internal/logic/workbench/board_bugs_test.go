package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

type fakeBoardBugStore struct {
	rows  []repo.WorkbenchBoardRow
	err   error
	calls int
	user  string
	since time.Time
}

func (f *fakeBoardBugStore) FindBoardBugs(_ context.Context, user string, since time.Time) ([]repo.WorkbenchBoardRow, error) {
	f.calls++
	f.user = user
	f.since = since
	return f.rows, f.err
}
func bugString(s string) *string { return &s }
func bugFixture(id, status, severity, phase, requirement string, now time.Time) repo.WorkbenchBoardRow {
	row := repo.WorkbenchBoardRow{ID: id, WorkItemType: "bug", Title: "缺陷 " + id, Status: "pending", BugID: bugString(id), BugTitle: bugString("缺陷 " + id), BugStatus: bugString(status), BugSeverity: bugString(severity), BugDiscoveryPhase: bugString(phase), AssigneeUserID: bugString("u"), UpdatedAt: now, CreatedAt: now}
	if requirement != "" {
		row.RequirementID = bugString(requirement)
		row.RequirementTitle = bugString(requirement)
	}
	return row
}
func attachBugsForTest(t *testing.T, s *BoardService, store *fakeBoardBugStore) *BoardService {
	t.Helper()
	setter, ok := any(s).(interface {
		WithBugs(repo.WorkbenchBoardBugRepository) *BoardService
	})
	if !ok {
		t.Fatal("BoardService does not expose independent Bug repository: WithBugs missing")
	}
	return setter.WithBugs(store)
}
func bugCardIDs(c BoardColumnDTO) []string {
	ids := []string{}
	for _, g := range c.Groups {
		for _, card := range g.Cards {
			ids = append(ids, card.ID)
		}
	}
	return ids
}
func bugGroupKind(t *testing.T, g BoardGroupDTO) string {
	t.Helper()
	raw, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	kind, _ := fields["kind"].(string)
	return kind
}
func TestWorkbenchBugsStatesWindowAndIdentity(t *testing.T) {
	now := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
	since := completedBoardSince(now)
	old := since.Add(-time.Second)
	store := &fakeBoardBugStore{}
	for _, status := range []string{"new", "reopened", "suspended", "handling", "resolved", "closed", "verifying", "rejected", "unknown"} {
		row := bugFixture(status, status, "trivial", "test", "", now)
		row.HasMaterials = true // task material flags must never determine a Bug column
		if status == "closed" {
			row.CompletedAt = &since
		}
		store.rows = append(store.rows, row)
	}
	stale := bugFixture("stale", "closed", "major", "test", "", now)
	stale.CompletedAt = &old
	missing := bugFixture("missing", "closed", "major", "test", "", now)
	store.rows = append(store.rows, stale, missing)
	s := attachBugsForTest(t, NewBoardService(&fakeBoardRepository{}), store)
	s.now = func() time.Time { return now }
	got, err := s.Query(context.Background(), " u ")
	if err != nil {
		t.Fatal(err)
	}
	wants := [][]string{{"bug:new", "bug:reopened", "bug:suspended"}, {"bug:handling"}, {"bug:resolved"}, {"bug:closed"}}
	for i, c := range got.Columns {
		if !reflect.DeepEqual(bugCardIDs(c), wants[i]) || c.Count != len(wants[i]) {
			t.Errorf("column %s ids=%v count=%d want=%v", c.Status, bugCardIDs(c), c.Count, wants[i])
		}
		for _, g := range c.Groups {
			for _, card := range g.Cards {
				if card.Priority != "P4" || card.Bug == nil || card.ID != "bug:"+card.Bug.ID || card.Status != c.Status {
					t.Errorf("invalid bug card: %+v", card)
				}
			}
		}
	}
	if store.calls != 1 || store.user != "u" || !store.since.Equal(since) {
		t.Fatalf("dependency arguments=%+v", store)
	}
}
func TestWorkbenchBugsGroupAndPriorityOrder(t *testing.T) {
	now := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
	tasks := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{{ID: "task", Title: "task", Status: "pending", TaskPriority: "P3", RequirementID: bugString("req"), RequirementTitle: bugString("req"), UpdatedAt: now}}}
	store := &fakeBoardBugStore{rows: []repo.WorkbenchBoardRow{
		bugFixture("z", "new", "blocker", "test", "req", now), bugFixture("b", "new", "major", "test", "req", now), bugFixture("a", "new", "major", "test", "req", now), bugFixture("p4", "new", "trivial", "test", "req", now),
		bugFixture("canary", "new", "critical", "canary", "", now), bugFixture("linked-canary", "new", "minor", "canary", "req", now), bugFixture("prod", "new", "minor", "prod", "", now), bugFixture("linked-prod", "new", "critical", "prod", "req", now), bugFixture("unlinked", "new", "blocker", "test", "", now), bugFixture("new-req", "new", "major", "test", "req-only-bug", now),
	}}
	s := attachBugsForTest(t, NewBoardService(tasks), store)
	s.now = func() time.Time { return now }
	got, err := s.Query(context.Background(), "u")
	if err != nil {
		t.Fatal(err)
	}
	c := got.Columns[0]
	want := []string{"bug:canary", "bug:prod", "bug:new-req", "task", "bug:z", "bug:linked-prod", "bug:a", "bug:b", "bug:linked-canary", "bug:p4", "bug:unlinked"}
	if !reflect.DeepEqual(bugCardIDs(c), want) {
		t.Fatalf("card order=%v want=%v", bugCardIDs(c), want)
	}
	if len(c.Groups) != 4 {
		t.Fatalf("groups=%+v", c.Groups)
	}
	if bugGroupKind(t, c.Groups[0]) != "production_bug" || c.Groups[0].RequirementID != "" || c.Groups[1].RequirementID != "req-only-bug" || c.Groups[2].RequirementID != "req" || bugGroupKind(t, c.Groups[3]) != "unlinked_bug" || c.Groups[3].RequirementID != "" {
		t.Fatalf("group identities=%+v", c.Groups)
	}
}
func TestWorkbenchBugsTypeFiltersAndMissions(t *testing.T) {
	for _, filter := range []string{"all", "task", "bug", "unscheduled", "overdue", "due_today", "starts_today"} {
		t.Run(filter, func(t *testing.T) {
			now := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
			store := &fakeBoardBugStore{rows: []repo.WorkbenchBoardRow{bugFixture("one", "new", "major", "test", "", now)}}
			tasks := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{{ID: "task", Title: "task", Status: "pending"}}}
			missions := &fakeMissionStore{rows: []model.BoardMissionRow{{ID: "mission", Status: "pending", Title: "mission"}}}
			s := attachBugsForTest(t, NewBoardService(tasks), store).WithMissions(missions)
			s.now = func() time.Time { return now }
			got, err := s.QueryWithMissions(context.Background(), "u", platformtypes.WorkbenchQuickFilter(filter))
			if err != nil {
				t.Fatal(err)
			}
			c := got.Columns[0]
			wantTask := filter != "bug"
			wantBug := filter == "all" || filter == "bug"
			kinds := map[string]int{}
			for _, g := range c.Groups {
				for _, card := range g.Cards {
					kinds[card.Kind]++
				}
			}
			if (kinds["task"] == 1) != wantTask || (kinds["bug"] == 1) != wantBug {
				t.Errorf("filter=%s kinds=%v", filter, kinds)
			}
			if filter == "bug" && (c.MissionCount != 0 || len(c.Missions) != 0 || missions.calls != 0) {
				t.Errorf("bug filter leaked missions: %+v calls=%d", c, missions.calls)
			}
			if filter == "task" && (c.MissionCount != 1 || len(c.Missions) != 1) {
				t.Errorf("task filter lost missions: %+v", c)
			}
			if !wantBug && store.calls != 0 {
				t.Errorf("filter=%s unnecessarily loaded bugs", filter)
			}
		})
	}
}
func TestWorkbenchBugsFailureAndColumnConsistency(t *testing.T) {
	now := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
	failure := errors.New("bug database unavailable")
	store := &fakeBoardBugStore{err: failure}
	s := attachBugsForTest(t, NewBoardService(&fakeBoardRepository{}), store)
	s.now = func() time.Time { return now }
	if result, err := s.QueryWithMissions(context.Background(), "u"); !errors.Is(err, failure) || result != nil {
		t.Fatalf("failure hidden: result=%+v err=%v", result, err)
	}
	if _, err := s.QueryColumnPage(context.Background(), "u", BoardPending, "", 10); !errors.Is(err, failure) {
		t.Fatalf("column failure hidden: %v", err)
	}
	store.err = nil
	store.rows = []repo.WorkbenchBoardRow{bugFixture("one", "handling", "major", "test", "", now)}
	all, err := s.Query(context.Background(), "u")
	if err != nil {
		t.Fatal(err)
	}
	column, err := s.QueryColumnPage(context.Background(), "u", BoardInProgress, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(bugCardIDs(all.Columns[1]), bugCardIDs(column.Column)) || column.Column.Count != all.Columns[1].Count {
		t.Fatalf("column diverged: all=%+v column=%+v", all.Columns[1], column.Column)
	}
}

func TestWorkbenchBugCardSerializesAllAssigneeIDs(t *testing.T) {
	now := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
	row := bugFixture("multi", "handling", "major", "test", "req", now)
	row.AssigneeUserIDs = "user-a,user-b"
	card := boardCard(row, BoardInProgress)
	encoded, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := []any{"user-a", "user-b"}
	if !reflect.DeepEqual(got["assigneeUserIds"], want) {
		t.Fatalf("assigneeUserIds = %#v, want %#v", got["assigneeUserIds"], want)
	}
}

func TestWorkbenchBugOnlyRequirementGroupOrder(t *testing.T) {
	for _, state := range []struct {
		bug    string
		column BoardStatus
		task   string
	}{
		{"new", BoardPending, "pending"}, {"handling", BoardInProgress, "in_progress"}, {"resolved", BoardPendingReview, "pending_review"},
	} {
		t.Run(state.bug, func(t *testing.T) {
			now := time.Date(2026, 10, 8, 8, 0, 0, 0, time.UTC)
			tasks := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{{ID: "m-task", Title: "task", Status: state.task, HasMaterials: state.column == BoardPendingReview, RequirementID: bugString("task-req"), UpdatedAt: now}}}
			bugs := &fakeBoardBugStore{rows: []repo.WorkbenchBoardRow{
				bugFixture("z-bug", state.bug, "blocker", "prod", "completed-z", now),
				bugFixture("a-bug", state.bug, "trivial", "canary", "completed-a", now),
				bugFixture("b-bug", state.bug, "blocker", "prod", "completed-a", now),
			}}
			service := attachBugsForTest(t, NewBoardService(tasks), bugs)
			service.now = func() time.Time { return now }
			got, err := service.Query(context.Background(), "u")
			if err != nil {
				t.Fatal(err)
			}
			paginated, err := service.QueryColumnPage(context.Background(), "u", state.column, "", 10)
			if err != nil {
				t.Fatal(err)
			}
			for i := range got.Columns {
				if got.Columns[i].Status != state.column {
					continue
				}
				if !reflect.DeepEqual(got.Columns[i].Groups, paginated.Column.Groups) {
					t.Fatalf("first-page groups differ: full=%+v page=%+v", got.Columns[i].Groups, paginated.Column.Groups)
				}
			}
			wire, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Columns []struct {
					Groups []struct {
						SortKey *platformtypes.WorkbenchSortTuple `json:"sortKey"`
					} `json:"groups"`
				} `json:"columns"`
			}
			if err := json.Unmarshal(wire, &decoded); err != nil {
				t.Fatal(err)
			}
			for _, column := range decoded.Columns {
				for _, group := range column.Groups {
					if group.SortKey == nil || group.SortKey.ReferenceDay != "2026-10-08" || group.SortKey.ID == "" {
						t.Fatal("group sort contract missing", string(wire))
					}
				}
			}
			for _, column := range got.Columns {
				if column.Status != state.column {
					continue
				}
				ids := []string{}
				for _, group := range column.Groups {
					ids = append(ids, group.RequirementID)
				}
				if want := []string{"completed-a", "task-req", "completed-z"}; !reflect.DeepEqual(ids, want) {
					t.Fatalf("group order %v want %v", ids, want)
				}
				if want := []string{"bug:b-bug", "bug:a-bug"}; !reflect.DeepEqual(bugCardIDs(BoardColumnDTO{Groups: column.Groups[:1]}), want) {
					t.Fatal("Bug priority must remain independent of group order")
				}
			}
		})
	}
}
