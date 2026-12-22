package workbench

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

type fakeBoardRepository struct {
	rows               []repo.WorkbenchBoardRow
	transition         repo.WorkbenchTransitionRow
	mentions           []repo.WorkbenchMentionRow
	transitionErr      error
	markedCommentID    string
	requirementFetches int
	markMentionErr     error
}

func (f *fakeBoardRepository) Available() bool { return true }
func (f *fakeBoardRepository) FindBoardItems(context.Context, string, time.Time, ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	return f.rows, nil
}
func (f *fakeBoardRepository) FindBoardColumnItems(_ context.Context, _ string, _ time.Time, status string, cursor *repo.WorkbenchBoardCursor, limit int, filters ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, int, error) {
	filtered := make([]repo.WorkbenchBoardRow, 0)
	requirementCounts := make(map[string]int64)
	for _, row := range f.rows {
		if string(boardStatus(row)) == status {
			filtered = append(filtered, row)
			if row.RequirementID != nil {
				requirementCounts[*row.RequirementID]++
			}
		}
	}
	for index := range filtered {
		if filtered[index].RequirementID != nil {
			filtered[index].RequirementCount = requirementCounts[*filtered[index].RequirementID]
		}
	}
	total := len(filtered)
	start := 0
	if cursor != nil && cursor.LegacyOffset != nil {
		start = min(*cursor.LegacyOffset, len(filtered))
	} else if cursor != nil {
		for start < len(filtered) && filtered[start].ID <= cursor.ID {
			start++
		}
	}
	end := min(start+limit, total)
	return filtered[start:end], total, nil
}
func (f *fakeBoardRepository) FindBoardRequirementItems(_ context.Context, _ string, _ time.Time, status string, requirementIDs []string, filters ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	f.requirementFetches++
	wanted := make(map[string]struct{}, len(requirementIDs))
	for _, requirementID := range requirementIDs {
		wanted[requirementID] = struct{}{}
	}
	rows := make([]repo.WorkbenchBoardRow, 0)
	for _, row := range f.rows {
		if string(boardStatus(row)) != status || row.RequirementID == nil {
			continue
		}
		if _, exists := wanted[*row.RequirementID]; exists {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func TestBoardFirstPageHydratesUnscheduledRequirementSiblings(t *testing.T) {
	now := time.Date(2026, 8, 31, 8, 0, 0, 0, time.UTC)
	requirementID := "req-visible"
	requirementTitle := "啊啊啊笨笨笨"
	otherRequirementID := "req-other"
	otherRequirementTitle := "其他需求"
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "scheduled", Title: "牛逼克拉说", Status: "pending", UpdatedAt: now, PlannedEndAt: &now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "other", Title: "其他任务", Status: "pending", UpdatedAt: now, RequirementID: &otherRequirementID, RequirementTitle: &otherRequirementTitle},
		{ID: "unscheduled", Title: "hankin", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	response, err := service.QueryPaginated(context.Background(), "user-1", 1)
	if err != nil {
		t.Fatalf("QueryPaginated error: %v", err)
	}
	pending := response.Columns[0]
	if len(pending.Groups) != 1 || len(pending.Groups[0].Cards) != 2 {
		t.Fatalf("first page groups=%#v, want the complete visible requirement", pending.Groups)
	}
	if pending.Groups[0].Cards[0].ID != "scheduled" || pending.Groups[0].Cards[1].ID != "unscheduled" {
		t.Fatalf("first page cards=%#v, want scheduled and unscheduled siblings", pending.Groups[0].Cards)
	}
	if repository.requirementFetches != 1 {
		t.Fatalf("requirement fetches=%d, want 1", repository.requirementFetches)
	}
}

func TestBoardSkipsRequirementHydrationWhenPageContainsCompleteGroups(t *testing.T) {
	now := time.Date(2026, 8, 31, 8, 0, 0, 0, time.UTC)
	requirementA, requirementB := "req-a", "req-b"
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "work-a", Title: "任务 A", Status: "pending", UpdatedAt: now, RequirementID: &requirementA},
		{ID: "work-b", Title: "任务 B", Status: "pending", UpdatedAt: now, RequirementID: &requirementB},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	if _, err := service.QueryPaginated(context.Background(), "user-1", 2); err != nil {
		t.Fatalf("QueryPaginated error: %v", err)
	}
	if repository.requirementFetches != 0 {
		t.Fatalf("requirement fetches=%d, want 0 for complete groups", repository.requirementFetches)
	}
}
func (f *fakeBoardRepository) FindTransitionState(context.Context, string, string) (repo.WorkbenchTransitionRow, error) {
	return f.transition, f.transitionErr
}
func (f *fakeBoardRepository) FindMentions(context.Context, string, time.Time) ([]repo.WorkbenchMentionRow, error) {
	return f.mentions, nil
}
func (f *fakeBoardRepository) MarkMentionRead(_ context.Context, _, commentID string, _ time.Time) error {
	f.markedCommentID = commentID
	return f.markMentionErr
}

func TestBoardQueryClassifiesOnceAndSorts(t *testing.T) {
	now := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	requirementID := "req-1"
	requirementTitle := "支付能力升级"
	assigneeID := "user-1"
	assigneeName := "Abee"
	earlier := now.Add(-48 * time.Hour)
	later := now.Add(-24 * time.Hour)
	completed := now.Add(-2 * time.Hour)
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "pending-late", Title: "稍后任务", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle, AssigneeUserID: &assigneeID, AssigneeName: &assigneeName, PlannedStartAt: &later},
		{ID: "pending-early", Title: "优先任务", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle, AssigneeUserID: &assigneeID, AssigneeName: &assigneeName, PlannedStartAt: &earlier},
		{ID: "review", Title: "已有物料", Status: "in_progress", HasMaterials: true, UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "completed", Title: "最近完成", Status: "completed", CompletedAt: &completed, UpdatedAt: now},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	response, err := service.Query(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Query error: %v", err)
	}
	if got := response.Columns[0].Count; got != 2 {
		t.Fatalf("pending count=%d, want 2", got)
	}
	if got := response.Columns[0].Groups[0].Cards[0].ID; got != "pending-late" {
		t.Fatalf("first pending card=%q, want pending-late", got)
	}
	if got := response.Columns[2].Groups[0].Cards[0].Status; got != BoardPendingReview {
		t.Fatalf("material card status=%q, want pending_review", got)
	}
	if got := response.Columns[3].Groups[0].RequirementTitle; got != "未关联需求" {
		t.Fatalf("unlinked group=%q", got)
	}
}

func TestBoardSortMatchesLatestPRDTuple(t *testing.T) {
	now := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	cards := []BoardCardDTO{
		{ID: "future-far", Kind: "task", ScheduleStart: "2026-08-01T00:00:00Z", ScheduleEnd: "2026-08-14T23:59:59Z"},
		{ID: "unscheduled-task", Kind: "task"},
		{ID: "overdue-far", Kind: "task", ScheduleEnd: "2026-08-03T23:59:59Z"},
		{ID: "bug-with-residual-schedule", Kind: "bug", ScheduleEnd: "2026-08-10T23:59:59Z"},
		{ID: "future-near", Kind: "task", ScheduleStart: "2026-08-01T00:00:00Z", ScheduleEnd: "2026-08-11T23:59:59Z"},
		{ID: "overdue-near", Kind: "task", ScheduleStart: "2026-08-01T00:00:00Z", ScheduleEnd: "2026-08-09T23:59:59Z"},
		{ID: "hinted-overdue", Kind: "task", OverdueHint: true},
	}

	sortBoardCards(cards, now)
	got := make([]string, 0, len(cards))
	for _, card := range cards {
		got = append(got, card.ID)
	}
	want := []string{
		"overdue-near", "overdue-far", "hinted-overdue",
		"future-near", "future-far", "bug-with-residual-schedule", "unscheduled-task",
	}
	if len(got) != len(want) {
		t.Fatalf("sorted ids=%v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("sorted ids=%v, want %v", got, want)
		}
	}
}

func TestBoardSortsActionCardsByUrgencyPriorityTargetAndCreation(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 9, 4, 8, 0, 0, 0, time.UTC)
	progress := func(urgency string) *BoardTaskProgressDTO {
		return &BoardTaskProgressDTO{ResultID: "result", Urgency: urgency, ActionRequired: true, CalculationState: "VALID"}
	}
	cards := []BoardCardDTO{
		{ID: "no-action", Kind: "task", Priority: "P0"},
		{ID: "yellow-p0", Kind: "task", Priority: "P0", ScheduleEnd: "2026-09-05T00:00:00Z", CreatedAt: "2026-09-01T00:00:00Z", TaskProgress: progress("YELLOW")},
		{ID: "red-p1-late", Kind: "task", Priority: "P1", ScheduleEnd: "2026-09-06T00:00:00Z", CreatedAt: "2026-09-02T00:00:00Z", TaskProgress: progress("RED")},
		{ID: "red-p1-early", Kind: "task", Priority: "P1", ScheduleEnd: "2026-09-05T00:00:00Z", CreatedAt: "2026-09-03T00:00:00Z", TaskProgress: progress("RED")},
		{ID: "red-p0", Kind: "task", Priority: "P0", ScheduleEnd: "2026-09-07T00:00:00Z", CreatedAt: "2026-09-04T00:00:00Z", TaskProgress: progress("RED")},
	}
	sortBoardCards(cards, now)
	got := make([]string, 0, len(cards))
	for _, card := range cards {
		got = append(got, card.ID)
	}
	want := []string{"red-p0", "red-p1-early", "red-p1-late", "yellow-p0", "no-action"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sorted ids=%v, want %v", got, want)
	}
}

func TestBoardQuerySortsGloballyBeforeBuildingRequirementRuns(t *testing.T) {
	now := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	requirementA, requirementB := "req-a", "req-b"
	titleA, titleB := "需求 A", "需求 B"
	overdue := now.Add(-24 * time.Hour)
	future := now.Add(24 * time.Hour)
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "a-future", Title: "A 未超期", Status: "pending", UpdatedAt: now, RequirementID: &requirementA, RequirementTitle: &titleA, PlannedEndAt: &future},
		{ID: "b-overdue", Title: "B 已超期", Status: "pending", UpdatedAt: now, RequirementID: &requirementB, RequirementTitle: &titleB, PlannedEndAt: &overdue},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	response, err := service.Query(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Query error: %v", err)
	}
	if got := response.Columns[0].Groups[0].Cards[0].ID; got != "b-overdue" {
		t.Fatalf("first pending card=%q, want b-overdue", got)
	}
}

func TestGroupSortedBoardCardsConsolidatesNonAdjacentRequirements(t *testing.T) {
	cards := []BoardCardDTO{
		{ID: "a-first", ParentRequirementID: "req-a", ParentRequirementTitle: "需求 A"},
		{ID: "b-first", ParentRequirementID: "req-b", ParentRequirementTitle: "需求 B"},
		{ID: "a-second", ParentRequirementID: "req-a", ParentRequirementTitle: "需求 A"},
	}

	groups := groupSortedBoardCards(cards)
	if len(groups) != 2 {
		t.Fatalf("group count=%d, want 2: %#v", len(groups), groups)
	}
	if groups[0].RequirementID != "req-a" || len(groups[0].Cards) != 2 || groups[0].Cards[0].ID != "a-first" || groups[0].Cards[1].ID != "a-second" {
		t.Fatalf("first group=%#v, want consolidated requirement A", groups[0])
	}
	if groups[1].RequirementID != "req-b" || len(groups[1].Cards) != 1 || groups[1].Cards[0].ID != "b-first" {
		t.Fatalf("second group=%#v, want requirement B", groups[1])
	}
}

func TestBoardQueryPaginatesColumnsWithOpaqueCursor(t *testing.T) {
	now := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	requirementID := "req-1"
	requirementTitle := "需求一"
	secondRequirementID := "req-2"
	secondRequirementTitle := "需求二"
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "work-1", Title: "任务一", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "work-2", Title: "任务二", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "work-3", Title: "任务三", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "work-4", Title: "任务四", Status: "pending", UpdatedAt: now, RequirementID: &secondRequirementID, RequirementTitle: &secondRequirementTitle},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	response, err := service.QueryPaginated(context.Background(), "user-1", 2)
	if err != nil {
		t.Fatalf("QueryPaginated error: %v", err)
	}
	pending := response.Columns[0]
	if pending.Count != 4 || len(pending.Groups) != 1 || len(pending.Groups[0].Cards) != 3 || !pending.HasMore || pending.NextCursor == "" {
		t.Fatalf("unexpected first page: %#v", pending)
	}
	next, err := service.QueryColumnPage(context.Background(), "user-1", BoardPending, pending.NextCursor, 2)
	if err != nil {
		t.Fatalf("QueryColumnPage error: %v", err)
	}
	if next.Column.Count != 4 || len(next.Column.Groups) != 2 || next.Column.Groups[0].Cards[0].ID != "work-3" || next.Column.Groups[1].Cards[0].ID != "work-4" || next.Column.HasMore {
		t.Fatalf("unexpected next page: %#v", next.Column)
	}
	if _, err := service.QueryColumnPage(context.Background(), "user-1", BoardPending, "not-a-cursor", 2); !errors.Is(err, ErrInvalidBoardCursor) {
		t.Fatalf("invalid cursor error=%v", err)
	}
	if _, err := service.QueryColumnPage(context.Background(), "user-1", BoardInProgress, pending.NextCursor, 2); !errors.Is(err, ErrInvalidBoardCursor) {
		t.Fatalf("cross-column cursor error=%v", err)
	}
	legacyCursor := base64.RawURLEncoding.EncodeToString([]byte("1"))
	legacy, err := service.QueryColumnPage(context.Background(), "user-1", BoardPending, legacyCursor, 1)
	if err != nil {
		t.Fatalf("legacy cursor error: %v", err)
	}
	if got := legacy.Column.Groups[0].Cards[0].ID; got != "work-2" {
		t.Fatalf("legacy next card=%q, want work-2", got)
	}
	upgraded, err := decodeBoardCursor(legacy.Column.NextCursor, BoardPending)
	if err != nil || upgraded == nil || upgraded.LegacyOffset != nil || upgraded.ID != "work-2" {
		t.Fatalf("upgraded cursor=%#v error=%v", upgraded, err)
	}
}

func TestBoardKeysetCursorDoesNotSkipAfterCrossColumnMove(t *testing.T) {
	now := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	requirementID := "req-1"
	requirementTitle := "需求一"
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "work-1", Title: "任务一", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "work-2", Title: "任务二", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "work-3", Title: "任务三", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
		{ID: "work-4", Title: "任务四", Status: "pending", UpdatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	first, err := service.QueryPaginated(context.Background(), "user-1", 2)
	if err != nil {
		t.Fatalf("QueryPaginated error: %v", err)
	}
	cursor := first.Columns[0].NextCursor
	repository.rows[0].Status = "in_progress"

	next, err := service.QueryColumnPage(context.Background(), "user-1", BoardPending, cursor, 2)
	if err != nil {
		t.Fatalf("QueryColumnPage error: %v", err)
	}
	if got := []string{next.Column.Groups[0].Cards[0].ID, next.Column.Groups[0].Cards[1].ID}; got[0] != "work-3" || got[1] != "work-4" {
		t.Fatalf("next page ids=%v, want [work-3 work-4]", got)
	}
}

func TestBoardTransitionRules(t *testing.T) {
	now := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	repository := &fakeBoardRepository{transition: repo.WorkbenchTransitionRow{ID: "work-1", Status: "pending", UpdatedAt: now}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now.Add(time.Minute) }

	response, err := service.ValidateTransition(context.Background(), "user-1", "work-1", BoardInProgress, now.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("Transition error: %v", err)
	}
	if response.From != BoardPending || response.To != BoardInProgress || !response.ExpectedUpdatedAt.Equal(now) {
		t.Fatalf("unexpected transition: %#v", response)
	}

	if _, err := service.ValidateTransition(context.Background(), "user-1", "work-1", BoardPendingReview, now.Format(time.RFC3339Nano)); !errors.Is(err, ErrPendingReviewAutomated) {
		t.Fatalf("pending_review error=%v", err)
	}
	if _, err := service.ValidateTransition(context.Background(), "user-1", "work-1", BoardInProgress, now.Add(-time.Minute).Format(time.RFC3339Nano)); !errors.Is(err, repo.ErrWorkbenchItemConflict) {
		t.Fatalf("stale version error=%v", err)
	}

	repository.transition.Status = "completed"
	if _, err := service.ValidateTransition(context.Background(), "user-1", "work-1", BoardInProgress, now.Format(time.RFC3339Nano)); !errors.Is(err, ErrForbiddenBoardMove) {
		t.Fatalf("completed rollback error=%v", err)
	}
}

func TestOperationBoardTaskSkipsIntermediateStatuses(t *testing.T) {
	now := time.Date(2026, 9, 23, 8, 0, 0, 0, time.UTC)
	repository := &fakeBoardRepository{transition: repo.WorkbenchTransitionRow{ID: "operation-1", Status: "pending", TaskKind: "operation", UpdatedAt: now}}
	service := NewBoardService(repository)

	if _, err := service.ValidateTransition(context.Background(), "user-1", "operation-1", BoardInProgress, now.Format(time.RFC3339Nano)); !errors.Is(err, ErrForbiddenBoardMove) {
		t.Fatalf("operation task in_progress error=%v, want ErrForbiddenBoardMove", err)
	}
	if transition, err := service.ValidateTransition(context.Background(), "user-1", "operation-1", BoardCompleted, now.Format(time.RFC3339Nano)); err != nil || transition.To != BoardCompleted {
		t.Fatalf("operation task completion transition=%#v err=%v", transition, err)
	}
}

func TestBoardCardExposesTaskKind(t *testing.T) {
	now := time.Now().UTC()
	card := boardCard(repo.WorkbenchBoardRow{ID: "operation-1", Title: "操作任务", TaskKind: "operation", CreatedAt: now, UpdatedAt: now}, BoardPending)
	if card.TaskKind != "operation" {
		t.Fatalf("task kind = %q, want operation", card.TaskKind)
	}
}

func TestMentionsCountsUnreadAndMarksRead(t *testing.T) {
	now := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	repository := &fakeBoardRepository{mentions: []repo.WorkbenchMentionRow{
		{ID: "comment-1", RequirementID: "req-1", RequirementTitle: "需求一", Content: "@你 请确认", CreatedAt: now, AuthorID: "author-1", AuthorName: "Black"},
		{ID: "comment-2", RequirementID: "req-2", RequirementTitle: "需求二", Content: "已处理", CreatedAt: now, AuthorID: "author-2", AuthorName: "Alan", Read: true},
	}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }

	response, err := service.Mentions(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Mentions error: %v", err)
	}
	if response.UnreadCount != 1 || len(response.List) != 2 || response.List[0].Type != "mention" {
		t.Fatalf("unexpected mentions: %#v", response)
	}
	if err := service.MarkMentionRead(context.Background(), "user-1", "comment-1"); err != nil {
		t.Fatalf("MarkMentionRead error: %v", err)
	}
	if repository.markedCommentID != "comment-1" {
		t.Fatalf("marked=%q", repository.markedCommentID)
	}
}

func TestMarkMentionReadPreservesNotFound(t *testing.T) {
	repository := &fakeBoardRepository{markMentionErr: repo.ErrWorkbenchMentionNotFound}
	service := NewBoardService(repository)

	err := service.MarkMentionRead(context.Background(), "user-1", "missing-comment")
	if !errors.Is(err, repo.ErrWorkbenchMentionNotFound) {
		t.Fatalf("error=%v, want ErrWorkbenchMentionNotFound", err)
	}
}

func TestBoardCardExposesWaitingTaskProgressProjection(t *testing.T) {
	t.Parallel()
	resultID, state, resultType := "result-1", "WAITING_AI_RESULT", "BLOCKED"
	urgency, actionCode, actionText := "RED", "RESOLVE_BLOCKER", "处理阻塞"
	reason, abeeStatus := "存在阻塞", "CREATED"
	now := time.Now().UTC()
	card := boardCard(repo.WorkbenchBoardRow{
		ID: "work-1", Title: "任务", Status: "in_progress", TaskPriority: "P1", CreatedAt: now, UpdatedAt: now,
		ProgressResultID: &resultID, ProgressState: &state, ProgressResultType: &resultType,
		ProgressUrgency: &urgency, ProgressActionCode: &actionCode, ProgressActionText: &actionText,
		ProgressReasonText: &reason, ProgressAbeeStatus: &abeeStatus,
	}, BoardInProgress)
	if card.TaskProgress == nil || card.TaskProgress.CalculationState != "WAITING_AI_RESULT" {
		t.Fatalf("task progress = %#v", card.TaskProgress)
	}
}

func TestBoardCardKeepsBugSeverityPriority(t *testing.T) {
	t.Parallel()
	severity := "blocker"
	now := time.Now().UTC()
	card := boardCard(repo.WorkbenchBoardRow{
		ID: "work-bug-1", WorkItemType: "bug", Title: "Bug", Status: "in_progress",
		TaskPriority: "P3", BugSeverity: &severity, CreatedAt: now, UpdatedAt: now,
	}, BoardInProgress)
	if card.Priority != "P0" {
		t.Fatalf("bug priority = %q", card.Priority)
	}
}

func TestCompletedBoardUsesCompletionTimeWithinSevenDays(t *testing.T) {
	now := time.Date(2026, 9, 10, 17, 0, 0, 0, time.UTC)     // 上海 9 月 11 日 01:00
	boundary := time.Date(2026, 9, 4, 16, 0, 0, 0, time.UTC) // 上海 9 月 5 日零点
	old := boundary.Add(-time.Second)
	recent := now.Add(-time.Hour)
	service := NewBoardService(&fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "recent", Status: "completed", CompletedAt: &recent, UpdatedAt: old},
		{ID: "boundary", Status: "completed", CompletedAt: &boundary, UpdatedAt: old},
		{ID: "old-but-edited-now", Status: "completed", CompletedAt: &old, UpdatedAt: now},
		{ID: "missing-completion", Status: "completed", UpdatedAt: now},
		{ID: "pending", Status: "pending", UpdatedAt: old},
	}})
	service.now = func() time.Time { return now }
	response, err := service.Query(context.Background(), "user-1")
	if err != nil {
		t.Fatal(err)
	}
	completed := response.Columns[3]
	if completed.Count != 2 {
		t.Fatalf("completed count=%d, want 2", completed.Count)
	}
	ids := map[string]bool{}
	for _, group := range completed.Groups {
		for _, card := range group.Cards {
			ids[card.ID] = true
		}
	}
	if !ids["recent"] || !ids["boundary"] || len(ids) != 2 {
		t.Fatalf("completed cards=%v", ids)
	}
	if response.Columns[0].Count != 1 {
		t.Fatal("completion window affected pending tasks")
	}
}
