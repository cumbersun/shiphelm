package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	queryreqbug "gateai_aicp/apps/backend/internal/queryengine/sources/requirement_bug"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGetQueryResourceSupportsRequirementBug(t *testing.T) {
	resource, err := getQueryResource("requirement_bug")
	if err != nil {
		t.Fatalf("getQueryResource: %v", err)
	}
	if resource.Entity != queryreqbug.RequirementBugResource.Entity {
		t.Fatalf("entity=%q, want %q", resource.Entity, queryreqbug.RequirementBugResource.Entity)
	}
}

func TestRequirementBugDefaultFilterRequiresRequirementID(t *testing.T) {
	_, enabled, err := getDefaultFieldParamValue(&QuerySearchRequest{}, "requirement_id")
	if err == nil {
		t.Fatal("empty requirementId should fail")
	}
	if enabled {
		t.Fatal("empty requirementId must not be enabled")
	}

	value, enabled, err := getDefaultFieldParamValue(&QuerySearchRequest{RequirementID: " req-1 "}, "requirement_id")
	if err != nil {
		t.Fatalf("getDefaultFieldParamValue: %v", err)
	}
	if !enabled {
		t.Fatal("requirementId should be enabled")
	}
	if value != "req-1" {
		t.Fatalf("value=%v, want req-1", value)
	}
}

func TestRequirementBugDefaultFilterSQLBindsRequirementID(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), nil)
	state := newQueryBuildState(queryreqbug.RequirementBugResource)
	sql, args, err := l.buildDefaultFilterSQL(&QuerySearchRequest{RequirementID: "req-1"}, queryreqbug.RequirementBugResource, state)
	if err != nil {
		t.Fatalf("buildDefaultFilterSQL: %v", err)
	}
	if !strings.Contains(sql, "b.requirement_id") {
		t.Fatalf("sql missing requirement_id: %s", sql)
	}
	if !strings.Contains(sql, "deleted_at IS NULL") {
		t.Fatalf("sql missing soft-delete: %s", sql)
	}
	if strings.Contains(sql, "space_id") {
		t.Fatalf("sql should not include space_id: %s", sql)
	}
	found := false
	for _, arg := range args {
		if arg == "req-1" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("args=%v, want req-1", args)
	}
}

func TestRequirementBugResourceDefaultFieldsHaveOnePlaceholder(t *testing.T) {
	for _, field := range queryreqbug.DefaultFields {
		if field == nil || field.Key != "requirement_id" {
			continue
		}
		resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if n := strings.Count(resolved.Expression, "?"); n != 1 {
			t.Fatalf("placeholder count=%d, want 1", n)
		}
		return
	}
	t.Fatal("requirement_id default field not found")
}

func TestSearchRequirementBugRejectsMissingRequirementID(t *testing.T) {
	l, _, cleanup := newRequirementBugSearchLogic(t)
	defer cleanup()

	_, err := l.Search(&QuerySearchRequest{Entity: "requirement_bug"})
	if err == nil || !strings.Contains(err.Error(), "requirementId is required") {
		t.Fatalf("err=%v, want requirementId is required", err)
	}
}

func TestSearchRequirementBugFiltersByRequirementAndSupportsSort(t *testing.T) {
	l, mock, cleanup := newRequirementBugSearchLogic(t)
	defer cleanup()

	listSQL := `(?is)SELECT DISTINCT .+FROM bugs b .+requirement_id::text = \$2.+ORDER BY b\.created_at DESC NULLS LAST,b\.id DESC`
	countSQL := `(?is)SELECT COUNT\(DISTINCT\("b"\."id"\)\) FROM bugs b .+requirement_id::text =`

	mock.ExpectQuery(listSQL).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(countSQL).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	resp, err := l.Search(&QuerySearchRequest{
		Entity:        "requirement_bug",
		RequirementID: "req-1",
		Filter: QueryFilterNode{
			Field:    "title",
			Operator: "contains",
			Value:    "日历",
		},
		Sort: []QuerySort{{Key: "created_at", Direction: "desc"}},
		Page: 1,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if resp.Entity != "requirement_bug" {
		t.Fatalf("entity=%q, want requirement_bug", resp.Entity)
	}
	if resp.Pagination.Total != 0 {
		t.Fatalf("total=%d, want 0", resp.Pagination.Total)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSearchRequirementBugBuildsFilterSQL(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), nil)
	state := newQueryBuildState(queryreqbug.RequirementBugResource)

	titleSQL, titleArgs, err := l.buildFilterSQL(&QueryFilterNode{
		Field: "title", Operator: "contains", Value: "日历",
	}, state)
	if err != nil {
		t.Fatalf("title filter: %v", err)
	}
	if !strings.Contains(strings.ToUpper(titleSQL), "ILIKE") && !strings.Contains(titleSQL, "LIKE") {
		t.Fatalf("title sql=%s", titleSQL)
	}
	if len(titleArgs) == 0 {
		t.Fatal("title filter missing args")
	}

	createdSQL, _, err := l.buildFilterSQL(&QueryFilterNode{
		Field: "created_at", Operator: "gte", Value: "2026-01-01",
	}, state)
	if err != nil {
		t.Fatalf("created_at filter: %v", err)
	}
	if !strings.Contains(createdSQL, "b.created_at") {
		t.Fatalf("created_at sql=%s", createdSQL)
	}

	updatedSQL, _, err := l.buildFilterSQL(&QueryFilterNode{
		Field: "updated_at", Operator: "lte", Value: "2026-12-31",
	}, state)
	if err != nil {
		t.Fatalf("updated_at filter: %v", err)
	}
	if !strings.Contains(updatedSQL, "b.updated_at") {
		t.Fatalf("updated_at sql=%s", updatedSQL)
	}
}

func newRequirementBugSearchLogic(t *testing.T) (*SearchQueryLogic, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("gorm: %v", err)
	}
	logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	return logic, mock, func() { _ = sqlDB.Close() }
}
func TestSearchRequirementBugSortsByNumericBugSequence(t *testing.T) {
	l, mock, cleanup := newRequirementBugSearchLogic(t)
	defer cleanup()

	listSQL := `(?is)SELECT DISTINCT .+FROM bugs b .+requirement_id::text = \$2.+ORDER BY b\.bug_seq DESC NULLS LAST,b\.id DESC`
	countSQL := `(?is)SELECT COUNT\(DISTINCT\("b"\."id"\)\) FROM bugs b .+requirement_id::text =`

	mock.ExpectQuery(listSQL).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(countSQL).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	resp, err := l.Search(&QuerySearchRequest{
		Entity:        "requirement_bug",
		RequirementID: "req-1",
		Filter: QueryFilterNode{
			Field:    "title",
			Operator: "contains",
			Value:    "日历",
		},
		Sort: []QuerySort{{Key: "bug_seq", Direction: "desc"}},
		Page: 1,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if resp.Entity != "requirement_bug" {
		t.Fatalf("entity=%q, want requirement_bug", resp.Entity)
	}
	if resp.Pagination.Total != 0 {
		t.Fatalf("total=%d, want 0", resp.Pagination.Total)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
