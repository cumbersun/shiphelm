package workbench

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

type filterBoardRepository struct {
	fakeBoardRepository
	filters          []platformtypes.WorkbenchBoardFilter
	failure          error
	completionBounds []time.Time
}

func (f *filterBoardRepository) FindBoardItems(_ context.Context, _ string, completedSince time.Time, filters ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	f.filters = append(f.filters, filters...)
	f.completionBounds = append(f.completionBounds, completedSince)
	return f.rows, f.failure
}
func (f *filterBoardRepository) FindBoardColumnItems(_ context.Context, _ string, completedSince time.Time, status string, _ *repo.WorkbenchBoardCursor, _ int, filters ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, int, error) {
	f.filters = append(f.filters, filters...)
	f.completionBounds = append(f.completionBounds, completedSince)
	if status != "pending" {
		return nil, 0, f.failure
	}
	return f.rows, 9, f.failure
}
func (f *filterBoardRepository) FindBoardRequirementItems(_ context.Context, _ string, completedSince time.Time, _ string, _ []string, filters ...platformtypes.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	f.filters = append(f.filters, filters...)
	f.completionBounds = append(f.completionBounds, completedSince)
	return nil, f.failure
}
func TestBoardQuickFilterPropagationAndMidnightCursor(t *testing.T) {
	now := time.Date(2026, 9, 10, 17, 0, 0, 0, time.UTC)
	reqID := "req"
	repository := &filterBoardRepository{fakeBoardRepository: fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
		{ID: "a", Status: "pending", RequirementID: &reqID, RequirementCount: 3},
		{ID: "b", Status: "pending"},
	}}}
	service := NewBoardService(repository)
	service.now = func() time.Time { return now }
	result, err := service.QueryPaginated(context.Background(), "u", 1, platformtypes.WorkbenchQuickFilterDueToday)
	if err != nil {
		t.Fatal(err)
	}
	column := result.Columns[0]
	if column.Count != 9 || !column.HasMore || column.NextCursor == "" {
		t.Fatalf("column=%+v", column)
	}
	if len(repository.filters) != 5 {
		t.Fatalf("expected four column queries and hydration, got %d", len(repository.filters))
	}
	for _, f := range repository.filters {
		if f.QuickFilter != platformtypes.WorkbenchQuickFilterDueToday || f.FilterReferenceDay.Format("2006-01-02") != "2026-09-11" {
			t.Fatalf("filter=%+v", f)
		}
	}
	raw, _ := base64.RawURLEncoding.DecodeString(column.NextCursor)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	if payload["referenceDay"] != "2026-09-10" || payload["filterReferenceDay"] != "2026-09-11" {
		t.Fatalf("cursor=%s", raw)
	}
	now = now.Add(24 * time.Hour)
	repository.filters = nil
	_, err = service.QueryColumnPage(context.Background(), "u", BoardPending, column.NextCursor, 1, platformtypes.WorkbenchQuickFilterDueToday)
	if err != nil {
		t.Fatal(err)
	}
	if repository.filters[0].FilterReferenceDay.Format("2006-01-02") != "2026-09-11" {
		t.Fatal("filter day changed at midnight")
	}
	_, err = service.QueryColumnPage(context.Background(), "u", BoardPending, column.NextCursor, 1, platformtypes.WorkbenchQuickFilterOverdue)
	if !errors.Is(err, ErrInvalidBoardCursor) {
		t.Fatalf("cross-filter cursor error=%v", err)
	}
	legacy := base64.RawURLEncoding.EncodeToString([]byte("0"))
	_, err = service.QueryColumnPage(context.Background(), "u", BoardPending, legacy, 1, platformtypes.WorkbenchQuickFilterDueToday)
	if !errors.Is(err, ErrInvalidBoardCursor) {
		t.Fatalf("legacy filtered cursor error=%v", err)
	}
}
func TestBoardQuickFilterUnpaginatedAndDependencyFailure(t *testing.T) {
	repository := &filterBoardRepository{}
	service := NewBoardService(repository)
	_, err := service.Query(context.Background(), "u", platformtypes.WorkbenchQuickFilterUnscheduled)
	if err != nil || len(repository.filters) != 1 || repository.filters[0].QuickFilter != platformtypes.WorkbenchQuickFilterUnscheduled {
		t.Fatalf("filter not forwarded: %v %+v", err, repository.filters)
	}
	repository.failure = errors.New("database failed")
	if _, err = service.QueryPaginated(context.Background(), "u", 10, platformtypes.WorkbenchQuickFilterOverdue); !errors.Is(err, repository.failure) {
		t.Fatalf("database error=%v", err)
	}
	if _, err = service.Query(context.Background(), "u", platformtypes.WorkbenchQuickFilter("invalid")); err == nil {
		t.Fatal("invalid filter accepted")
	}
}

func TestCompletionWindowUsesShanghaiCalendarDaysAcrossQueryPaths(t *testing.T) {
	for _, hour := range []int{0, 15, 16, 23} {
		t.Run(time.Date(2026, 9, 10, hour, 0, 0, 0, time.UTC).Format(time.RFC3339), func(t *testing.T) {
			now := time.Date(2026, 9, 10, hour, 0, 0, 0, time.UTC)
			// UTC 16:00 后上海已进入 9 月 11 日，起点随之从 9 月 4 日变成 9 月 5 日。
			expected := time.Date(2026, 9, 3, 16, 0, 0, 0, time.UTC)
			if hour >= 16 {
				expected = expected.AddDate(0, 0, 1)
			}
			reqID := "req"
			repository := &filterBoardRepository{fakeBoardRepository: fakeBoardRepository{rows: []repo.WorkbenchBoardRow{
				{ID: "a", Status: "pending", RequirementID: &reqID, RequirementCount: 3},
				{ID: "b", Status: "pending"},
			}}}
			service := NewBoardService(repository)
			service.now = func() time.Time { return now }
			if _, err := service.Query(context.Background(), "u"); err != nil {
				t.Fatal(err)
			}
			if _, err := service.QueryPaginated(context.Background(), "u", 1); err != nil {
				t.Fatal(err)
			}
			if _, err := service.QueryColumnPage(context.Background(), "u", BoardPending, "", 1); err != nil {
				t.Fatal(err)
			}
			if len(repository.completionBounds) != 8 {
				t.Fatalf("queries=%d, want 8 including hydration", len(repository.completionBounds))
			}
			for _, filter := range repository.filters {
				if !filter.SortReferenceDay.Equal(now.UTC().Truncate(24 * time.Hour)) {
					t.Fatalf("sorting date changed: %s", filter.SortReferenceDay)
				}
			}
			for _, bound := range repository.completionBounds {
				if !bound.Equal(expected) {
					t.Fatalf("window start=%s, want %s", bound, expected)
				}
			}
		})
	}
}
