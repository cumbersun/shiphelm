package logic

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

type meegleBaselineRoleStub struct{}

func (meegleBaselineRoleStub) IsSystemAdmin(context.Context, string) (bool, error) {
	return true, nil
}

func (meegleBaselineRoleStub) IsSpaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}

func (meegleBaselineRoleStub) IsSpaceAdmin(context.Context, string, string) (bool, error) {
	return false, nil
}

func (meegleBaselineRoleStub) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

func TestMeegleBaselineReturnsUnconfiguredWhenBaseURLIsEmpty(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	svcCtx := &svc.ServiceContext{RoleAssignmentsModel: meegleBaselineRoleStub{}}

	got, err := NewMeegleBaselineLogic(ctx, svcCtx).GetMeegleBaseline("year", "", "", true)
	if err != nil {
		t.Fatalf("GetMeegleBaseline: %v", err)
	}
	if got.Configured {
		t.Fatalf("expected configured=false")
	}
	if got.Period != "year" {
		t.Fatalf("period = %q, want year", got.Period)
	}
	if len(got.Items) != 0 || len(got.RoleItems) != 0 || len(got.Trend) != 0 || len(got.BucketKeys) != 0 {
		t.Fatalf("expected empty baseline payload, got %+v", got)
	}
}

func TestMeegleBaselineFetchesConfiguredSyncService(t *testing.T) {
	var gotPath string
	var gotPeriod string
	var gotFrom string
	var gotTo string
	var gotExcludeOutliers string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotPeriod = r.URL.Query().Get("period")
		gotFrom = r.URL.Query().Get("from")
		gotTo = r.URL.Query().Get("to")
		gotExcludeOutliers = r.URL.Query().Get("excludeDeliveryOutliers")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"configured": false,
			"period": "quarter",
			"bucket_keys": ["0-7天"],
			"items": [{"segment": "复杂", "count": 8, "avg_days": 12.5, "median_days": 10.0, "p90_days": 20.0, "buckets": [{"label": "0-7天", "count": 3}]}],
			"role_items": [{"segment": "多研发角色", "count": 5, "avg_days": 11.5, "median_days": 9.0, "p90_days": 18.0, "buckets": [{"label": "0-7天", "count": 2}]}],
			"trend": [{"period": "2026Q1", "segment": "复杂", "count": 8, "median_days": 10.0, "avg_days": 12.5}],
			"total": 8
		}`))
	}))
	defer server.Close()

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	svcCtx := &svc.ServiceContext{
		Config: config.Config{MeegleMetric: config.MeegleMetricConf{
			BaseURL:        server.URL,
			TimeoutSeconds: 2,
		}},
		RoleAssignmentsModel: meegleBaselineRoleStub{},
	}

	got, err := NewMeegleBaselineLogic(ctx, svcCtx).GetMeegleBaseline("quarter", "2026-04-01", "2026-07-01", false)
	if err != nil {
		t.Fatalf("GetMeegleBaseline: %v", err)
	}
	if gotPath != "/api/meegle/baseline" || gotPeriod != "quarter" {
		t.Fatalf("called %s?period=%s, want /api/meegle/baseline?period=quarter", gotPath, gotPeriod)
	}
	if gotFrom != "2026-04-01" || gotTo != "2026-07-01" {
		t.Fatalf("forwarded from/to = %q/%q, want 2026-04-01/2026-07-01", gotFrom, gotTo)
	}
	if gotExcludeOutliers != "false" {
		t.Fatalf("forwarded excludeDeliveryOutliers = %q, want false", gotExcludeOutliers)
	}
	if !got.Configured {
		t.Fatalf("expected configured=true after successful fetch")
	}
	if got.Total != 8 || len(got.Items) != 1 || got.Items[0].Segment != "复杂" {
		t.Fatalf("unexpected response: %+v", got)
	}
	if len(got.RoleItems) != 1 || got.RoleItems[0].Segment != "多研发角色" || got.RoleItems[0].Count != 5 {
		t.Fatalf("unexpected role segments: %+v", got.RoleItems)
	}
}

func TestMeegleBaselineDetailsFetchesConfiguredSyncService(t *testing.T) {
	var gotPath string
	var gotSegment string
	var gotFrom string
	var gotTo string
	var gotLimit string
	var gotExcludeOutliers string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotSegment = r.URL.Query().Get("segment")
		gotFrom = r.URL.Query().Get("from")
		gotTo = r.URL.Query().Get("to")
		gotLimit = r.URL.Query().Get("limit")
		gotExcludeOutliers = r.URL.Query().Get("excludeDeliveryOutliers")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"configured": true,
			"segment": "快速",
			"total": 1,
			"items": [{
				"story_id": "story-1",
				"story_name": "慢需求",
				"delivery_days": 24.5,
				"segment": "快速"
			}]
		}`))
	}))
	defer server.Close()

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	svcCtx := &svc.ServiceContext{
		Config: config.Config{MeegleMetric: config.MeegleMetricConf{
			BaseURL:        server.URL,
			TimeoutSeconds: 2,
		}},
		RoleAssignmentsModel: meegleBaselineRoleStub{},
	}

	got, err := NewMeegleBaselineLogic(ctx, svcCtx).GetMeegleBaselineDetails("快速", "2026-06-01", "2026-06-30", "50", true)
	if err != nil {
		t.Fatalf("GetMeegleBaselineDetails: %v", err)
	}
	if gotPath != "/api/meegle/baseline/details" || gotSegment != "快速" || gotLimit != "50" {
		t.Fatalf("called %s?segment=%s&limit=%s, want details endpoint", gotPath, gotSegment, gotLimit)
	}
	if gotFrom != "2026-06-01" || gotTo != "2026-06-30" {
		t.Fatalf("forwarded from/to = %q/%q, want 2026-06-01/2026-06-30", gotFrom, gotTo)
	}
	if gotExcludeOutliers != "true" {
		t.Fatalf("forwarded excludeDeliveryOutliers = %q, want true", gotExcludeOutliers)
	}
	if !got.Configured || got.Total != 1 || len(got.Items) != 1 || got.Items[0].StoryID != "story-1" {
		t.Fatalf("unexpected response: %+v", got)
	}
}
