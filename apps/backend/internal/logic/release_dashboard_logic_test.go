package logic

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func TestReleaseDashboardWindowStartsOnMondayAndCoversFourteenDays(t *testing.T) {
	location, err := time.LoadLocation(releaseDashboardTimezone)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.August, 31, 18, 20, 0, 0, location)

	window := BuildReleaseDashboardWindow(now)

	if window.Today != "2026-08-31" || window.StartDate != "2026-08-31" || window.EndDate != "2026-09-13" {
		t.Fatalf("unexpected window: %#v", window)
	}
	if len(window.Weeks) != 2 || window.Weeks[1].StartDate != "2026-09-07" {
		t.Fatalf("unexpected weeks: %#v", window.Weeks)
	}
}

func TestClassifyReleaseStatus(t *testing.T) {
	today := mustDashboardDate(t, "2026-08-31")
	past := mustDashboardDate(t, "2026-08-30")
	future := mustDashboardDate(t, "2026-09-01")

	tests := []struct {
		name              string
		date              *time.Time
		requirementStatus string
		wantStatus        types.ReleaseDashboardStatus
		wantReason        *types.ReleaseDashboardAnomalyReason
	}{
		{name: "missing date", requirementStatus: "IN_PROGRESS", wantReason: reasonPtr(types.ReleaseDashboardAnomalyReleasedDateMissing)},
		{name: "completed requirement wins", date: &future, requirementStatus: "DONE", wantStatus: types.ReleaseDashboardStatus("COMPLETED")},
		{name: "today incomplete is pending", date: &today, requirementStatus: "IN_PROGRESS", wantStatus: types.ReleaseDashboardStatus("PENDING")},
		{name: "past incomplete is overdue", date: &past, requirementStatus: "IN_PROGRESS", wantStatus: types.ReleaseDashboardStatus("OVERDUE")},
		{name: "future incomplete is pending", date: &future, requirementStatus: "IN_PROGRESS", wantStatus: types.ReleaseDashboardStatus("PENDING")},
		{name: "node-like skipped value is not a dashboard anomaly", date: &today, requirementStatus: "SKIPPED", wantStatus: types.ReleaseDashboardStatus("PENDING")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotStatus, gotReason := ClassifyReleaseStatus(today, tt.date, tt.requirementStatus)
			if gotStatus != tt.wantStatus {
				t.Fatalf("status=%q want=%q", gotStatus, tt.wantStatus)
			}
			if !sameReason(gotReason, tt.wantReason) {
				t.Fatalf("reason=%v want=%v", gotReason, tt.wantReason)
			}
		})
	}
}

func TestNormalizeReleaseDashboardClientTypes(t *testing.T) {
	got := NormalizeReleaseDashboardClientTypes([]string{" web ", "PC", "ios", "Android", "H5", "BE", "web"})
	want := []string{"APP", "WEB", "H5", "BE"}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got=%v want=%v", got, want)
		}
	}
}

func TestSelectReleaseDashboardSpaceScope(t *testing.T) {
	allowed := []types.ReleaseDashboardSpaceOption{
		{ID: "6c6c376f-d0c1-49e3-a708-64c7b11f43fc", Name: "研发空间"},
		{ID: "b06ca973-334b-49ef-93ac-18d1760f66d5", Name: "业务空间"},
	}

	t.Run("blank selection keeps every authorized space", func(t *testing.T) {
		got, err := selectReleaseDashboardSpaceIDs(allowed, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0] != allowed[0].ID || got[1] != allowed[1].ID {
			t.Fatalf("unexpected scope: %v", got)
		}
	})

	t.Run("authorized selection narrows the query scope", func(t *testing.T) {
		got, err := selectReleaseDashboardSpaceIDs(allowed, []string{allowed[1].ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] != allowed[1].ID {
			t.Fatalf("unexpected scope: %v", got)
		}
	})

	t.Run("forged selection is forbidden", func(t *testing.T) {
		_, err := selectReleaseDashboardSpaceIDs(allowed, []string{"f6a77839-2986-47de-9406-d2aa994e5dbf"})
		if !errors.Is(err, ErrReleaseDashboardForbidden) {
			t.Fatalf("expected forbidden, got %v", err)
		}
	})
}

func TestBuildReleaseDashboardSpaceOptionsKeepsEachSpaceBusinessTreeSeparate(t *testing.T) {
	spaces := []types.ReleaseDashboardSpaceOption{
		{ID: "space-a", Name: "空间 A"},
		{ID: "space-b", Name: "空间 B"},
	}
	rows := []model.ReleaseDashboardBusinessRow{
		{SpaceID: "space-a", ID: "parent-a", Name: "一级 A"},
		{SpaceID: "space-a", ID: "child-a", Name: "二级 A", ParentID: "parent-a"},
		{SpaceID: "space-b", ID: "parent-b", Name: "一级 B"},
	}

	got := buildReleaseDashboardSpaceOptions(spaces, rows)
	if len(got) != 2 || len(got[0].BusinessOptions) != 1 || len(got[0].BusinessOptions[0].Children) != 1 {
		t.Fatalf("unexpected space A tree: %#v", got)
	}
	if got[0].BusinessOptions[0].Children[0].ID != "child-a" || got[1].BusinessOptions[0].ID != "parent-b" {
		t.Fatalf("businesses leaked across spaces: %#v", got)
	}
}

func TestBuildReleaseDashboardResponseSeparatesNormalRowsAndAnomalies(t *testing.T) {
	now := mustDashboardDate(t, "2026-08-31")
	window := BuildReleaseDashboardWindow(now)
	response := emptyReleaseDashboard(window, now)
	rows := []model.ReleaseDashboardRow{
		{
			ID: "normal", RequirementNo: "REQ-1", Title: "正常需求", Priority: "P1",
			ReleasedDate: sql.NullTime{Time: now, Valid: true}, RequirementStatus: "IN_PROGRESS",
			BusinessID: "business-1", BusinessName: "增长", ClientTypesJSON: `["APP","WEB","BE"]`, ProductManagersJSON: `[]`,
		},
		{
			ID: "completed", RequirementNo: "REQ-2", Title: "已完成需求", Priority: "P0",
			ReleasedDate: sql.NullTime{Time: now, Valid: true}, RequirementStatus: "DONE",
			BusinessID: "business-1", BusinessName: "增长", ClientTypesJSON: `["APP"]`, ProductManagersJSON: `[]`,
		},
		{
			ID: "anomaly", RequirementNo: "REQ-3", Title: "异常需求", Priority: "P0",
			ReleasedDate: sql.NullTime{}, ClientTypesJSON: `[]`, ProductManagersJSON: `[]`,
		},
	}

	buildReleaseDashboardResponse(response, rows, nil, window, 1)

	if response.Metrics.TodayPlannedCount != 2 || response.Metrics.TodayCompletedCount != 1 || response.Metrics.TodayCompletionRatio != 0.5 {
		t.Fatalf("unexpected metrics: %#v", response.Metrics)
	}
	if len(response.Metrics.TodayPlatformCounts) != 3 || response.Metrics.TodayPlatformCounts[2].ClientType != "BE" || response.Metrics.TodayPlatformCounts[2].Count != 1 {
		t.Fatalf("unexpected today platform counts: %#v", response.Metrics.TodayPlatformCounts)
	}
	if len(response.ClientTypeDistribution.Items) != 3 || response.ClientTypeDistribution.Items[2].ClientType != "BE" || response.ClientTypeDistribution.Items[2].Count != 1 {
		t.Fatalf("unexpected client distribution: %#v", response.ClientTypeDistribution)
	}
	if response.AnomalySummary.Total != 1 || len(response.AnomalySummary.ReasonCounts) != 1 {
		t.Fatalf("unexpected anomalies: %#v", response.AnomalySummary)
	}
	if response.Calendar[0].Days[1].Preview == nil {
		t.Fatal("empty calendar previews must serialize as [] instead of null")
	}
}

func TestConvertReleaseDashboardRowUsesReleasedDate(t *testing.T) {
	releasedDate := time.Date(2026, time.August, 31, 0, 0, 0, 0, time.UTC)
	item, reasons := convertReleaseDashboardRow(model.ReleaseDashboardRow{
		ID: "requirement-1", RequirementNo: "REQ-1", Title: "发布需求", Priority: "P1",
		ReleasedDate: sql.NullTime{Time: releasedDate, Valid: true}, RequirementStatus: "IN_PROGRESS",
		ClientTypesJSON: `[]`, ProductManagersJSON: `[]`,
	}, "2026-08-31")

	if len(reasons) != 0 {
		t.Fatalf("unexpected anomaly reasons: %v", reasons)
	}
	if item.ReleasedDate != "2026-08-31" {
		t.Fatalf("releasedDate=%q want=%q", item.ReleasedDate, "2026-08-31")
	}
	if item.PlannedReleaseAt != releasedDate.Unix() {
		t.Fatalf("plannedReleaseAt=%d want=%d", item.PlannedReleaseAt, releasedDate.Unix())
	}
}

func mustDashboardDate(t *testing.T, value string) time.Time {
	t.Helper()
	location, _ := time.LoadLocation(releaseDashboardTimezone)
	date, err := time.ParseInLocation("2006-01-02", value, location)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

func reasonPtr(reason types.ReleaseDashboardAnomalyReason) *types.ReleaseDashboardAnomalyReason {
	return &reason
}

func sameReason(left, right *types.ReleaseDashboardAnomalyReason) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}
