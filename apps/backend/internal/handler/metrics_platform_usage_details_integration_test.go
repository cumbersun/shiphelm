package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"sort"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Temporary tables and a rolled-back transaction keep the regression isolated.
func TestPlatformUsageDetailsPostgres(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("set METRICS_TEST_DSN for PostgreSQL integration tests")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	tx := db.Begin()
	defer tx.Rollback()
	uid := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012d", n) }
	for _, query := range []string{
		`create temp table requirements (id uuid, requirement_no text, title text, requirement_type text default 'PRODUCT', template_name_snapshot text default '产品需求', status text, created_at timestamptz, completed_at timestamptz, project_id uuid, lead_business_id uuid, deleted_at timestamptz)`,
		`create temp table projects (id uuid, name text, space_id uuid, lead_business_id uuid, deleted_at timestamptz)`,
		`create temp table business (id uuid, name text, parent_id uuid, status text default 'ACTIVE', deleted_at timestamptz)`,
		`create temp table space_business (business_id uuid, space_id uuid, deleted_at timestamptz)`,
		`create temp table requirement_business (requirement_id uuid, business_id uuid)`,
		`create temp table requirement_nodes (requirement_id uuid, node_code text, title text, started_at timestamptz, deleted_at timestamptz)`,
	} {
		if err := tx.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		id, parent   int
		name, status string
	}{
		{101, 0, "一级 A", "ACTIVE"}, {102, 101, "二级 A1", "ACTIVE"}, {103, 101, "二级 A2", "ACTIVE"},
		{104, 0, "一级 B（零值）", "ACTIVE"}, {105, 104, "二级 B（零值）", "ACTIVE"},
		{106, 0, "停用一级", "INACTIVE"}, {107, 106, "停用父级下的二级", "ACTIVE"},
		{108, 0, "测试一级", "ACTIVE"}, {109, 108, "测试二级", "ACTIVE"},
	} {
		var parent any
		if row.parent != 0 {
			parent = uid(row.parent)
		}
		if err := tx.Exec(`insert into business(id,name,parent_id,status) values (?,?,?,?)`, uid(row.id), row.name, parent, row.status).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		id, owner int
		space     string
	}{
		{201, 102, uid(301)}, {202, 105, uid(302)}, {203, 102, metricsExcludedTestSpaceID},
	} {
		if err := tx.Exec(`insert into projects(id,name,space_id,lead_business_id) values (?,?,?,?)`, uid(row.id), fmt.Sprintf("项目%d", row.id), row.space, uid(row.owner)).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		business int
		space    string
	}{{101, uid(301)}, {104, uid(302)}, {108, metricsExcludedTestSpaceID}} {
		if err := tx.Exec(`insert into space_business(business_id,space_id) values (?,?)`, uid(row.business), row.space).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		id, project, owner         int
		status, created, completed string
		deleted                    bool
	}{
		{1, 201, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{2, 201, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{3, 201, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{4, 201, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{5, 201, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{6, 201, 103, "ACTIVE", "2026-01-10", "2026-01-20", false},
		{7, 201, 103, "DONE", "2025-12-01", "2026-01-20", false},
		{8, 201, 101, "DONE", "2026-01-10", "2026-02-15", false},
		{9, 0, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{10, 201, 107, "DONE", "2026-01-10", "2026-01-20", false},
		{11, 203, 0, "DONE", "2026-01-10", "2026-01-20", false},
		{12, 201, 109, "DONE", "2026-01-10", "2026-01-20", false},
		{13, 201, 0, "DONE", "2026-01-10", "2026-01-20", true},
		{14, 201, 101, "DONE", "2025-12-31T16:00:00Z", "2025-12-31T16:00:00Z", false},
		{15, 201, 0, "DONE", "2026-01-31T16:00:00Z", "2026-01-31T16:00:00Z", false},
		{16, 201, 0, "DONE", "2025-12-01", "", false},
	} {
		var project, owner, deleted any
		if row.project != 0 {
			project = uid(row.project)
		}
		if row.owner != 0 {
			owner = uid(row.owner)
		}
		if row.deleted {
			deleted = "2026-01-25"
		}
		if err := tx.Exec(`insert into requirements(id,requirement_no,title,status,created_at,completed_at,project_id,lead_business_id,deleted_at) values (?,?,?,?,?::timestamptz,nullif(?,'')::timestamptz,?,?,?::timestamptz)`, uid(row.id), fmt.Sprintf("REQ-%d", row.id), fmt.Sprintf("需求%d", row.id), row.status, row.created, row.completed, project, owner, deleted).Error; err != nil {
			t.Fatal(err)
		}
	}
	// One of five created/completed requirements has a usable delivery-cycle start.
	if err := tx.Exec(`insert into requirement_nodes(requirement_id,node_code,title,started_at) values (?,'research_1','需求方案设计','2026-01-11')`, uid(1)).Error; err != nil {
		t.Fatal(err)
	}
	// Cross-business collaborators do not multiply or reassign the main owner.
	for _, bid := range []int{101, 102, 104, 105} {
		if err := tx.Exec(`insert into requirement_business(requirement_id,business_id) values (?,?)`, uid(1), uid(bid)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := &svc.ServiceContext{DefaultDB: tx}
	ctx.Config.Auth.DisableMiddleware = true
	call := func(t *testing.T, params url.Values) deliveryCycleDetailsResp {
		t.Helper()
		w := httptest.NewRecorder()
		GetMetricsPlatformUsageDetailsHandler(ctx)(w, httptest.NewRequest("GET", "/api/metrics/platform-usage/details?"+params.Encode(), nil))
		if w.Code != 200 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Data deliveryCycleDetailsResp `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Data
	}
	assertCohort := func(t *testing.T, business, space, project, metric string, want []int) {
		t.Helper()
		params := url.Values{"metric": {metric}, "from": {"2026-01-01"}, "to": {"2026-01-31"}, "limit": {"2"}, "requirementStatus": {"completed"}, "excludeDeliveryOutliers": {"true"}}
		if business != "" {
			params.Set("businessId", business)
		}
		if space != "" {
			params.Set("spaceId", space)
		}
		if project != "" {
			params.Set("projectId", project)
		}
		filter := parseMetricsFilter(httptest.NewRequest("GET", "/?"+params.Encode(), nil))
		count, err := loadMetricsPlatformThroughput(context.Background(), tx, filter)
		if err != nil {
			t.Fatal(err)
		}
		expectedCount := count.Total.Created
		if metric == "completed" {
			expectedCount = count.Total.Completed
		}
		if expectedCount != int64(len(want)) {
			t.Fatalf("count=%+v expected IDs=%v", count.Total, want)
		}
		ids := []string{}
		for offset := 0; offset <= len(want)+2; offset += 2 {
			params.Set("offset", fmt.Sprint(offset))
			data := call(t, params)
			if data.Total != len(want) || data.HasMore != (offset+len(data.Items) < len(want)) || !data.Configured || data.Source != "codrive" || data.Segment != metric {
				t.Fatalf("params=%v response=%+v", params, data)
			}
			for _, item := range data.Items {
				ids = append(ids, item.RequirementID)
				if item.RequirementID != item.StoryID || item.StoryKey == "" || item.StoryName == "" || item.CreateAt == "" || item.Status == "" || item.DeliveryDays != nil {
					t.Fatalf("invalid detail mapping: %+v", item)
				}
				if metric == "completed" && (item.Status != "DONE" || item.FinishTime == "") {
					t.Fatalf("invalid completion cohort: %+v", item)
				}
			}
		}
		expectedIDs := []string{}
		for _, id := range want {
			expectedIDs = append(expectedIDs, uid(id))
		}
		sort.Strings(ids)
		sort.Strings(expectedIDs)
		if !reflect.DeepEqual(ids, expectedIDs) {
			t.Fatalf("detail IDs=%v expected=%v", ids, expectedIDs)
		}
		// Status and outlier controls are irrelevant to this event cohort.
		params.Set("offset", "0")
		params.Set("limit", "500")
		params.Set("requirementStatus", "all")
		params.Set("excludeDeliveryOutliers", "false")
		if data := call(t, params); data.Total != len(want) || len(data.Items) != len(want) {
			t.Fatalf("switches changed cohort: %+v", data)
		}
	}
	t.Run("five throughput rows despite one valid delivery sample", func(t *testing.T) {
		assertCohort(t, uid(102), "", "", "created", []int{1, 2, 3, 4, 5})
		assertCohort(t, uid(102), "", "", "completed", []int{1, 2, 3, 4, 5})
		from, _ := parseMetricsTime("2026-01-01", false)
		to, _ := parseMetricsTime("2026-01-31", true)
		where, args := (metricsFilter{BusinessID: uid(102), From: &from, To: &to}).where(1)
		var cycle []struct{ Cnt int }
		if err := tx.Raw(deliveryCycleOverviewQuery(where, false), args...).Scan(&cycle).Error; err != nil {
			t.Fatal(err)
		}
		if len(cycle) != 1 || cycle[0].Cnt != 1 {
			t.Fatalf("cycle fixture must reproduce one valid sample: %+v", cycle)
		}
	})
	t.Run("independent event windows and matching hierarchy", func(t *testing.T) {
		for _, tc := range []struct {
			business, space, project string
			created, completed       []int
		}{
			{"", "", "", []int{1, 2, 3, 4, 5, 6, 8, 9, 10, 14}, []int{1, 2, 3, 4, 5, 7, 9, 10, 14}},
			{uid(101), "", "", []int{1, 2, 3, 4, 5, 6, 8, 14}, []int{1, 2, 3, 4, 5, 7, 14}},
			{uid(103), "", "", []int{6}, []int{7}},
			{metricsDirectParentBusinessIDPrefix + uid(101), "", "", []int{8, 14}, []int{14}},
			{metricsUnassignedBusinessID, "", "", []int{9, 10}, []int{9, 10}},
			{"", uid(301), "", []int{1, 2, 3, 4, 5, 6, 8, 10, 14}, []int{1, 2, 3, 4, 5, 7, 10, 14}},
			{"", "", uid(201), []int{1, 2, 3, 4, 5, 6, 8, 10, 14}, []int{1, 2, 3, 4, 5, 7, 10, 14}},
			{uid(105), "", "", nil, nil},
			{"", metricsExcludedTestSpaceID, "", nil, nil},
			{uid(109), "", "", nil, nil},
		} {
			assertCohort(t, tc.business, tc.space, tc.project, "created", tc.created)
			assertCohort(t, tc.business, tc.space, tc.project, "completed", tc.completed)
		}
	})
}
