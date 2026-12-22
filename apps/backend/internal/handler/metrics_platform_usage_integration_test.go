package handler

import (
	"context"
	"fmt"
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Temporary tables and a rolled-back transaction never modify application data.
func TestPlatformUsagePostgres(t *testing.T) {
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
		`create temp table requirements (id uuid, status text, created_at timestamptz, completed_at timestamptz, project_id uuid, lead_business_id uuid, deleted_at timestamptz)`,
		`create temp table projects (id uuid, space_id uuid, lead_business_id uuid, deleted_at timestamptz)`,
		`create temp table business (id uuid, name text, parent_id uuid, status text default 'ACTIVE', deleted_at timestamptz)`,
		`create temp table space_business (business_id uuid, space_id uuid, deleted_at timestamptz)`,
		`create temp table requirement_business (requirement_id uuid, business_id uuid)`,
	} {
		if err := tx.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		id     int
		name   string
		parent int
		status string
	}{
		{101, "一级 A", 0, "ACTIVE"}, {102, "二级 A1", 101, "ACTIVE"}, {103, "二级 A2", 101, "ACTIVE"},
		{104, "一级 B（零值）", 0, "ACTIVE"}, {105, "二级 B1（零值）", 104, "ACTIVE"},
		{106, "停用一级", 0, "INACTIVE"}, {107, "停用父级下的二级", 106, "ACTIVE"},
		{108, "测试一级", 0, "ACTIVE"}, {109, "测试二级", 108, "ACTIVE"},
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
		id    int
		space string
		owner int
	}{
		{201, uid(301), 102}, {202, uid(302), 105}, {203, metricsExcludedTestSpaceID, 102},
	} {
		if err := tx.Exec(`insert into projects(id,space_id,lead_business_id) values (?,?,?)`, uid(row.id), row.space, uid(row.owner)).Error; err != nil {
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
		id                         int
		status, created, completed string
		project, owner             int
		deleted                    bool
	}{
		{1, "DONE", "2025-12-01", "2026-01-15", 201, 103, false},
		{2, "ACTIVE", "2026-01-10", "", 201, 0, false},
		{3, "DONE", "2026-01-10", "2026-02-15", 201, 0, false},
		{4, "DONE", "2026-01-10", "2026-01-15", 201, 101, false},
		{5, "DONE", "2026-01-10", "2026-01-15", 0, 0, false},
		{6, "ACTIVE", "2026-01-10", "2026-01-15", 0, 0, false},
		{7, "DONE", "2026-01-10", "", 201, 0, false},
		{8, "DONE", "2026-01-10", "2026-01-15", 201, 0, true},
		{9, "DONE", "2026-01-10", "2026-01-15", 203, 0, false},
		{10, "DONE", "2026-01-10", "2026-01-15", 201, 109, false},
		{11, "DONE", "2025-12-01", "2026-02-15", 201, 0, false},
		{12, "DONE", "2026-01-10", "2026-01-15", 201, 107, false},
		{13, "DONE", "2026-01-31T16:00:00Z", "2026-01-31T16:00:00Z", 201, 0, false},
		{14, "DONE", "2025-12-31T16:00:00Z", "2025-12-31T16:00:00Z", 201, 101, false},
	} {
		var project, owner, deleted any
		if row.project != 0 {
			project = uid(row.project)
		}
		if row.owner != 0 {
			owner = uid(row.owner)
		}
		if row.deleted {
			deleted = "2026-01-20"
		}
		if err := tx.Exec(`insert into requirements(id,status,created_at,completed_at,project_id,lead_business_id,deleted_at) values (?,?,?::timestamptz,nullif(?,'')::timestamptz,?,?,?::timestamptz)`, uid(row.id), row.status, row.created, row.completed, project, owner, deleted).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Secondary associations do not change the main owner or multiply a requirement.
	for _, bid := range []int{101, 102, 104, 105} {
		if err := tx.Exec(`insert into requirement_business(requirement_id,business_id) values (?,?)`, uid(2), uid(bid)).Error; err != nil {
			t.Fatal(err)
		}
	}
	from, _ := parseMetricsTime("2026-01-01", false)
	to, _ := parseMetricsTime("2026-01-31", true)
	filter := metricsFilter{From: &from, To: &to, RequirementStatus: "completed", ExcludeDeliveryOutliers: true}
	load := func(t *testing.T, f metricsFilter) metricsPlatformUsageResp {
		t.Helper()
		data, err := loadMetricsPlatformThroughput(context.Background(), tx, f)
		if err != nil {
			t.Fatal(err)
		}
		var parentCreated, parentCompleted, childCreated, childCompleted int64
		for _, row := range data.ByParentBusiness {
			parentCreated += row.Created
			parentCompleted += row.Completed
		}
		for _, row := range data.ByBusiness {
			childCreated += row.Created
			childCompleted += row.Completed
		}
		if parentCreated != data.Total.Created || parentCompleted != data.Total.Completed || childCreated != data.Total.Created || childCompleted != data.Total.Completed {
			t.Fatalf("groups do not reconcile: %+v", data)
		}
		return data
	}
	assertGroup := func(t *testing.T, rows []metricsThroughputBusinessDTO, id string, created, completed int64) {
		t.Helper()
		for _, row := range rows {
			if row.BusinessID == id {
				if row.Created != created || row.Completed != completed {
					t.Fatalf("%s: got %+v want %d/%d", id, row, created, completed)
				}
				return
			}
		}
		t.Fatalf("missing group %s in %+v", id, rows)
	}
	t.Run("independent cohorts primary ownership zero values and unassigned", func(t *testing.T) {
		data := load(t, filter)
		if data.Total.Created != 8 || data.Total.Completed != 5 {
			t.Fatalf("totals=%+v", data.Total)
		}
		assertGroup(t, data.ByParentBusiness, uid(101), 5, 3)
		assertGroup(t, data.ByParentBusiness, uid(104), 0, 0)
		assertGroup(t, data.ByParentBusiness, metricsUnassignedBusinessID, 3, 2)
		assertGroup(t, data.ByBusiness, uid(102), 3, 0)
		assertGroup(t, data.ByBusiness, uid(103), 0, 1)
		assertGroup(t, data.ByBusiness, uid(105), 0, 0)
		assertGroup(t, data.ByBusiness, metricsDirectParentBusinessIDPrefix+uid(101), 2, 2)
		for _, row := range append(data.ByParentBusiness, data.ByBusiness...) {
			if row.BusinessID == uid(106) || row.BusinessID == uid(107) || row.BusinessID == uid(108) || row.BusinessID == uid(109) {
				t.Fatalf("hidden directory business: %+v", row)
			}
		}
		other := filter
		other.RequirementStatus = "all"
		other.ExcludeDeliveryOutliers = false
		otherData := load(t, other)
		if otherData.Total != data.Total {
			t.Fatalf("status/outlier controls changed throughput: %+v vs %+v", otherData.Total, data.Total)
		}
	})
	t.Run("space business and project filtering", func(t *testing.T) {
		for _, tc := range []struct {
			f                  metricsFilter
			created, completed int64
		}{
			{metricsFilter{SpaceID: uid(301), From: &from, To: &to}, 6, 4},
			{metricsFilter{BusinessID: uid(101), From: &from, To: &to}, 5, 3},
			{metricsFilter{BusinessID: uid(102), From: &from, To: &to}, 3, 0},
			{metricsFilter{BusinessID: metricsUnassignedBusinessID, From: &from, To: &to}, 3, 2},
			{metricsFilter{ProjectID: uid(201), From: &from, To: &to}, 6, 4},
			{metricsFilter{SpaceID: metricsExcludedTestSpaceID, From: &from, To: &to}, 0, 0},
			{metricsFilter{BusinessID: uid(109), From: &from, To: &to}, 0, 0},
		} {
			data := load(t, tc.f)
			if data.Total.Created != tc.created || data.Total.Completed != tc.completed {
				t.Fatalf("filter=%+v total=%+v want=%d/%d", tc.f, data.Total, tc.created, tc.completed)
			}
		}
	})
	t.Run("empty interval retains active business directory", func(t *testing.T) {
		future, _ := parseMetricsTime("2027-01-01", false)
		data := load(t, metricsFilter{From: &future})
		if data.Total.Created != 0 || data.Total.Completed != 0 {
			t.Fatalf("nonempty totals: %+v", data.Total)
		}
		assertGroup(t, data.ByParentBusiness, uid(101), 0, 0)
		assertGroup(t, data.ByBusiness, uid(102), 0, 0)
	})
	t.Run("unassigned filter matches its whole-platform group", func(t *testing.T) {
		all := load(t, filter)
		unassignedFilter := filter
		unassignedFilter.BusinessID = metricsUnassignedBusinessID
		filtered := load(t, unassignedFilter)
		assertGroup(t, all.ByParentBusiness, metricsUnassignedBusinessID, filtered.Total.Created, filtered.Total.Completed)
		assertGroup(t, filtered.ByParentBusiness, metricsUnassignedBusinessID, 3, 2)
		assertGroup(t, filtered.ByBusiness, metricsUnassignedBusinessID, 3, 2)
		if len(filtered.ByParentBusiness) != 1 || len(filtered.ByBusiness) != 1 {
			t.Fatalf("unassigned selection must contain only its corresponding groups: %+v", filtered)
		}
	})
}
