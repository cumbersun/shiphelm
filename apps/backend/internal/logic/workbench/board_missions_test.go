/**
 * @file apps/backend/internal/logic/workbench/board_missions_test.go
 * @module backend/logic/workbench
 * @description QueryWithMissions 必须并行挂 missions，且不得改动 Query() 产出的 groups/count。
 * @owner totoro-wbe
 */
package workbench

import (
	"context"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

type fakeMissionStore struct {
	rows             []model.BoardMissionRow
	err              error
	calls            int
	userID           string
	completedSince   time.Time
	filter           model.BoardMissionFilter
	blockFindStarted chan struct{}
	releaseFind      chan struct{}
}

func (f *fakeMissionStore) FindBoardMissions(_ context.Context, userID string, completedSince time.Time, filter model.BoardMissionFilter) ([]model.BoardMissionRow, error) {
	f.calls++
	f.userID = userID
	f.completedSince = completedSince
	f.filter = filter
	if f.blockFindStarted != nil {
		close(f.blockFindStarted)
	}
	if f.releaseFind != nil {
		<-f.releaseFind
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.rows, nil
}

func TestQueryWithMissionsKeepsGroupsAndAttachesCreatedAtDesc(t *testing.T) {
	now := time.Date(2026, 9, 18, 8, 0, 0, 0, time.UTC)
	requirementID := "req-1"
	requirementTitle := "支付能力升级"
	olderCompleted := now.Add(-8 * 24 * time.Hour)
	recentCompleted := now.Add(-2 * time.Hour)
	repository := &fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "task-1", Title: "节点任务", Status: "pending", UpdatedAt: now, CreatedAt: now, RequirementID: &requirementID, RequirementTitle: &requirementTitle},
	}}
	store := &fakeMissionStore{rows: []model.BoardMissionRow{
		{
			ID: "m-old", MissionNo: "2", Title: "旧任务", Priority: "P2", Status: "pending",
			CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now, AssigneeUserID: "user-1", AssigneeName: "Sara",
		},
		{
			ID: "m-new", MissionNo: "1", Title: "新任务", Priority: "P1", Status: "pending",
			PlannedStartAt: timePtr(time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)),
			PlannedEndAt:   timePtr(time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)),
			CreatedAt:      now, UpdatedAt: now, AssigneeUserID: "user-1", AssigneeName: "Sara", AssigneeAvatarURL: "https://example.com/a.png",
		},
		{ID: "m-progress", Title: "进行中", Status: "in_progress", CreatedAt: now, UpdatedAt: now},
		{ID: "m-review", Title: "已有交付物", Status: "in_progress", HasMaterials: true, CreatedAt: now, UpdatedAt: now},
		{ID: "m-done", Title: "完成", Status: "completed", CompletedAt: &recentCompleted, CreatedAt: now, UpdatedAt: now},
		{ID: "m-stale", Title: "过期完成", Status: "completed", CompletedAt: &olderCompleted, CreatedAt: now, UpdatedAt: now},
		{ID: "m-cancel", Title: "取消", Status: "canceled", CreatedAt: now, UpdatedAt: now},
	}}
	service := NewBoardService(repository).WithMissions(store)
	service.now = func() time.Time { return now }

	baseline, err := service.Query(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Query() error = %v", err)
	}
	got, err := service.QueryWithMissions(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("QueryWithMissions() error = %v", err)
	}
	if store.calls != 1 {
		t.Fatalf("FindBoardMissions calls = %d, want 1", store.calls)
	}
	if store.userID != "user-1" {
		t.Fatalf("owner userID = %q, want user-1", store.userID)
	}
	if !store.completedSince.Equal(completedBoardSince(now)) {
		t.Fatalf("completedSince = %v, want %v", store.completedSince, completedBoardSince(now))
	}
	if len(got.Columns) != len(baseline.Columns) {
		t.Fatalf("columns = %d, want %d", len(got.Columns), len(baseline.Columns))
	}
	for i := range baseline.Columns {
		if baseline.Columns[i].Count != got.Columns[i].Count {
			t.Fatalf("column %s count changed: got %d want %d", got.Columns[i].Status, got.Columns[i].Count, baseline.Columns[i].Count)
		}
		if !reflect.DeepEqual(baseline.Columns[i].Groups, got.Columns[i].Groups) {
			t.Fatalf("column %s groups changed", got.Columns[i].Status)
		}
	}
	pending := columnByStatus(t, got, BoardPending)
	if pending.Count != 1 || pending.MissionCount != 2 {
		t.Fatalf("pending count=%d missionCount=%d, want count=1 missionCount=2", pending.Count, pending.MissionCount)
	}
	if len(pending.Missions) != 2 || pending.Missions[0].ID != "m-new" || pending.Missions[1].ID != "m-old" {
		t.Fatalf("pending missions = %#v, want createdAt desc [m-new, m-old]", pending.Missions)
	}
	if pending.Missions[0].Kind != "mission" || pending.Missions[0].MissionNo != "1" || pending.Missions[0].ScheduleStart != "2026-09-14" || pending.Missions[0].ScheduleEnd != "2026-09-17" {
		t.Fatalf("pending mission dto = %#v", pending.Missions[0])
	}
	if pending.Missions[0].Assignee.Name != "Sara" || pending.Missions[0].Assignee.AvatarURL != "https://example.com/a.png" {
		t.Fatalf("assignee = %#v", pending.Missions[0].Assignee)
	}
	inProgress := columnByStatus(t, got, BoardInProgress)
	if inProgress.MissionCount != 1 || inProgress.Missions[0].ID != "m-progress" {
		t.Fatalf("in_progress missions = %#v", inProgress.Missions)
	}
	review := columnByStatus(t, got, BoardPendingReview)
	if review.MissionCount != 1 || review.Missions[0].ID != "m-review" || review.Missions[0].Status != BoardPendingReview {
		t.Fatalf("pending_review missions = %#v, want computed 待完成 from FINAL materials", review.Missions)
	}
	completed := columnByStatus(t, got, BoardCompleted)
	if completed.MissionCount != 1 || completed.Missions[0].ID != "m-done" {
		t.Fatalf("completed missions = %#v, want only in-window m-done", completed.Missions)
	}
}

type blockingBoardRepository struct {
	fakeBoardRepository
	started chan struct{}
	release chan struct{}
}

func (f *blockingBoardRepository) FindBoardItems(context.Context, string, time.Time, ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	if f.started != nil {
		close(f.started)
		f.started = nil
	}
	if f.release != nil {
		<-f.release
	}
	return f.rows, nil
}

func TestQueryWithMissionsRunsMissionsFetchConcurrently(t *testing.T) {
	itemsStarted := make(chan struct{})
	itemsRelease := make(chan struct{})
	store := &fakeMissionStore{
		blockFindStarted: make(chan struct{}),
		releaseFind:      make(chan struct{}),
	}
	service := NewBoardService(&blockingBoardRepository{started: itemsStarted, release: itemsRelease}).WithMissions(store)
	service.now = func() time.Time { return time.Date(2026, 9, 18, 8, 0, 0, 0, time.UTC) }

	done := make(chan error, 1)
	go func() {
		_, err := service.QueryWithMissions(context.Background(), "user-1")
		done <- err
	}()

	timeout := time.After(2 * time.Second)
	gotItems, gotMissions := false, false
	for !gotItems || !gotMissions {
		select {
		case <-itemsStarted:
			gotItems = true
			itemsStarted = nil
		case <-store.blockFindStarted:
			gotMissions = true
			store.blockFindStarted = nil
		case err := <-done:
			t.Fatalf("QueryWithMissions returned before both paths started: %v", err)
		case <-timeout:
			t.Fatalf("groups started=%v missions started=%v; want both in parallel", gotItems, gotMissions)
		}
	}
	close(itemsRelease)
	close(store.releaseFind)
	if err := <-done; err != nil {
		t.Fatalf("QueryWithMissions() error = %v", err)
	}
}

func TestQueryWithMissionsForwardsQuickFilter(t *testing.T) {
	now := time.Date(2026, 9, 10, 17, 0, 0, 0, time.UTC)
	for _, filter := range []platformtypes.WorkbenchQuickFilter{
		platformtypes.WorkbenchQuickFilterAll,
		platformtypes.WorkbenchQuickFilterUnscheduled,
		platformtypes.WorkbenchQuickFilterOverdue,
		platformtypes.WorkbenchQuickFilterDueToday,
		platformtypes.WorkbenchQuickFilterStartsToday,
	} {
		t.Run(string(filter), func(t *testing.T) {
			store := &fakeMissionStore{}
			service := NewBoardService(&fakeBoardRepository{}).WithMissions(store)
			service.now = func() time.Time { return now }
			if _, err := service.QueryWithMissions(context.Background(), "user-1", filter); err != nil {
				t.Fatalf("QueryWithMissions() error = %v", err)
			}
			if store.filter.QuickFilter != string(filter) {
				t.Fatalf("quickFilter = %q, want %q", store.filter.QuickFilter, filter)
			}
			if store.filter.ReferenceDay.Format("2006-01-02") != "2026-09-11" {
				t.Fatalf("referenceDay = %s, want 2026-09-11", store.filter.ReferenceDay.Format("2006-01-02"))
			}
		})
	}
}

func TestQueryWithMissionsWithoutStoreStillReturnsEmptyMissionSlices(t *testing.T) {
	service := NewBoardService(&fakeBoardRepository{})
	service.now = func() time.Time { return time.Date(2026, 9, 18, 8, 0, 0, 0, time.UTC) }
	got, err := service.QueryWithMissions(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("QueryWithMissions() error = %v", err)
	}
	for _, column := range got.Columns {
		if column.MissionCount != 0 || column.Missions == nil || len(column.Missions) != 0 {
			t.Fatalf("column %s missions = %#v, want empty slice", column.Status, column.Missions)
		}
	}
}

func columnByStatus(t *testing.T, response *BoardResponse, status BoardStatus) BoardColumnDTO {
	t.Helper()
	for _, column := range response.Columns {
		if column.Status == status {
			return column
		}
	}
	t.Fatalf("missing column %s", status)
	return BoardColumnDTO{}
}

func timePtr(value time.Time) *time.Time {
	return &value
}
