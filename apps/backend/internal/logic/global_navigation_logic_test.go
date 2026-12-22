package logic

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCollectGlobalNavigationSourcesReturnsPartialResultsAfterSourceTimeout(t *testing.T) {
	sources := []globalNavigationSource{
		{
			name: "requirements",
			search: func(context.Context) ([]types.GlobalSearchResult, error) {
				return []types.GlobalSearchResult{{Type: "requirement", TargetID: "req-1", Title: "支付改造"}}, nil
			},
		},
		{
			name: "bugs",
			search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		},
	}

	items, unavailable := collectGlobalNavigationSources(context.Background(), 20*time.Millisecond, 60*time.Millisecond, sources)
	if len(items) != 1 || items[0].TargetID != "req-1" {
		t.Fatalf("partial items = %#v, want fast source result", items)
	}
	if len(unavailable) != 1 || unavailable[0] != "bugs" {
		t.Fatalf("unavailable = %#v, want bugs", unavailable)
	}
}

type navigationRoleAssignmentsStub struct {
	owners map[string]bool
}

func (s navigationRoleAssignmentsStub) IsSystemAdmin(context.Context, string) (bool, error) {
	return false, nil
}

func (s navigationRoleAssignmentsStub) IsSpaceAdmin(context.Context, string, string) (bool, error) {
	return false, nil
}

func (s navigationRoleAssignmentsStub) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

func (s navigationRoleAssignmentsStub) IsSpaceOwner(_ context.Context, userID, spaceID string) (bool, error) {
	return s.owners[userID+":"+spaceID], nil
}

func TestScoreGlobalSearchResult(t *testing.T) {
	tests := []struct {
		name  string
		query string
		item  types.GlobalSearchResult
		want  float64
	}{
		{name: "exact id", query: "REQ-42", item: types.GlobalSearchResult{TargetID: "REQ-42", Title: "需求"}, want: 1000},
		{name: "exact title", query: "支付改造", item: types.GlobalSearchResult{Title: "支付改造", SpaceID: "space-1"}, want: 900},
		{name: "title prefix", query: "支付", item: types.GlobalSearchResult{Title: "支付改造"}, want: 700},
		{name: "title contains", query: "改造", item: types.GlobalSearchResult{Title: "支付改造"}, want: 500},
		{name: "parent contains", query: "支付", item: types.GlobalSearchResult{Title: "接口联调", RequirementName: "支付改造"}, want: 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scoreGlobalSearchResult(tt.query, tt.item); got != tt.want {
				t.Fatalf("scoreGlobalSearchResult() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRequirementGlobalSearchResultKeepsPresentationFields(t *testing.T) {
	item := requirementGlobalSearchResult(types.LifecycleRequirement{
		ID: "requirement-1", Title: "支付链路重构", RequirementNo: "REQ-1",
		ProjectID: "project-1", ProjectName: "研发平台", SpaceID: "space-1", SpaceName: "默认空间",
		Status: types.LifecycleRequirementStatus("in_progress"), Priority: "P1", UpdatedAt: 1720000000,
	})

	if item.Status != "in_progress" || item.Priority != "P1" {
		t.Fatalf("requirement presentation fields were lost: %#v", item)
	}
}

func TestBugGlobalSearchResultKeepsPresentationFields(t *testing.T) {
	item := bugGlobalSearchResult(types.BugListItemData{
		Id: "bug-1", BugNo: "BUG-1", Title: "登录异常", ProjectName: "研发平台",
		RequirementId: "requirement-1", RequirementNo: "REQ-1", Status: "handling", Severity: "critical",
		UpdatedAt: "2026-08-30T08:00:00Z",
	}, "space-1", "默认空间", "project-1")

	if item.Status != "handling" || item.Priority != "critical" {
		t.Fatalf("bug presentation fields were lost: %#v", item)
	}
}

func TestGlobalSearchFilterUsesOrWithinAFieldAndAndAcrossFields(t *testing.T) {
	filter := types.GlobalSearchFilter{
		Statuses:   []string{"handling", "reopened"},
		Priorities: []string{"blocker", "critical"},
		PersonID:   "user-1",
	}
	matching := types.GlobalSearchResult{Status: "reopened", Priority: "critical", PersonID: "user-1"}
	if !matchesGlobalSearchFilter(matching, filter) {
		t.Fatal("expected OR inside status/priority and AND across fields")
	}
	notMatching := matching
	notMatching.PersonID = "user-2"
	if matchesGlobalSearchFilter(notMatching, filter) {
		t.Fatal("expected a different person to fail the filter")
	}
}

func TestBuildGlobalSearchResponseKeepsScopedResultsFlatAndReportsOverflow(t *testing.T) {
	items := make([]types.GlobalSearchResult, 0, 25)
	for index := 0; index < 25; index++ {
		items = append(items, types.GlobalSearchResult{Type: "bug", TargetID: fmt.Sprintf("bug-%d", index), Title: fmt.Sprintf("BUG %d", index), UpdatedAt: int64(index)})
	}
	response := buildScopedGlobalSearchResponse(items, nil, 20)
	if response.Total != 25 || !response.HasMore || len(response.List) != 20 {
		t.Fatalf("unexpected scoped response: total=%d hasMore=%v list=%d", response.Total, response.HasMore, len(response.List))
	}
	if response.List[0].TargetID != "bug-24" {
		t.Fatalf("empty-keyword results should be newest first: %#v", response.List[0])
	}
}

func TestGlobalSearchRequiresCurrentSpace(t *testing.T) {
	logic := NewGlobalNavigationLogic(context.Background(), nil)
	if _, err := logic.Search("支付", ""); !errors.Is(err, ErrGlobalSearchSpaceRequired) {
		t.Fatalf("Search() error = %v, want %v", err, ErrGlobalSearchSpaceRequired)
	}
}

func TestResolveFavoritePageTarget(t *testing.T) {
	logic := NewGlobalNavigationLogic(context.Background(), nil)
	spaces := map[string]types.LifecycleSpace{
		"space-1": {ID: "space-1", Name: "空间一"},
	}

	globalPage, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/skills"),
		SpaceID:    navigationNullableString("spoofed-space"),
	}, spaces)
	if !ok || globalPage.Title != "SkillHub" || globalPage.SpaceID != "" {
		t.Fatalf("unexpected global page resolution: %#v, ok=%v", globalPage, ok)
	}

	spacePage, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/project-space/bugs"),
		SpaceID:    navigationNullableString("space-1"),
	}, spaces)
	if !ok || spacePage.SpaceID != "space-1" {
		t.Fatalf("unexpected space page resolution: %#v, ok=%v", spacePage, ok)
	}

	if _, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/project-space/bugs"),
		SpaceID:    navigationNullableString("missing-space"),
	}, spaces); ok {
		t.Fatal("expected an unavailable space page to be rejected")
	}
}

func TestResolveFavoritePageTargetUsesExactSpaceRole(t *testing.T) {
	spaces := map[string]types.LifecycleSpace{
		"managed-space": {ID: "managed-space", Name: "管理空间", IsSpaceAdmin: true},
		"member-space":  {ID: "member-space", Name: "成员空间"},
	}
	logic := NewGlobalNavigationLogic(context.Background(), nil)

	rolePage, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/admin/role-management"),
		SpaceID:    navigationNullableString("managed-space"),
	}, spaces)
	if !ok || rolePage.SpaceID != "managed-space" {
		t.Fatalf("space admin role page resolution = %#v, ok=%v", rolePage, ok)
	}

	if _, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/admin/role-management"),
		SpaceID:    navigationNullableString("member-space"),
	}, spaces); ok {
		t.Fatal("expected role management in a non-managed space to be rejected")
	}

	if _, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/admin/role-management"),
	}, spaces); ok {
		t.Fatal("expected space-scoped role management without space id to be rejected")
	}
}

func TestResolveFavoriteSpaceConfigurationAllowsExactSpaceOwner(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "owner-user")
	logic := NewGlobalNavigationLogic(ctx, &svc.ServiceContext{
		RoleAssignmentsModel: navigationRoleAssignmentsStub{owners: map[string]bool{
			"owner-user:owner-space": true,
		}},
	})
	spaces := map[string]types.LifecycleSpace{
		"owner-space":  {ID: "owner-space", Name: "负责空间"},
		"member-space": {ID: "member-space", Name: "成员空间"},
	}

	spaceConfig, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/project-space/space-management"),
		SpaceID:    navigationNullableString("owner-space"),
	}, spaces)
	if !ok || spaceConfig.SpaceID != "owner-space" {
		t.Fatalf("owner space configuration resolution = %#v, ok=%v", spaceConfig, ok)
	}

	if _, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/project-space/space-management"),
		SpaceID:    navigationNullableString("member-space"),
	}, spaces); ok {
		t.Fatal("expected a non-owner space configuration favorite to be rejected")
	}

	if _, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/admin/role-management"),
		SpaceID:    navigationNullableString("owner-space"),
	}, spaces); ok {
		t.Fatal("expected a space owner without space-admin role to be denied role management")
	}
}

func TestResolveFavoriteSystemAdminPagePermissions(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	})
	logic := NewGlobalNavigationLogic(ctx, nil)
	spaces := map[string]types.LifecycleSpace{
		"space-1": {ID: "space-1", Name: "空间一"},
	}

	rolePage, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/admin/role-management"),
		SpaceID:    navigationNullableString("space-1"),
	}, spaces)
	if !ok || rolePage.SpaceID != "space-1" {
		t.Fatalf("system admin role page resolution = %#v, ok=%v", rolePage, ok)
	}

	globalAdminPage, ok := logic.resolveFavoriteTarget(navigationFavoriteRow{
		TargetType: "page",
		PageKey:    navigationNullableString("/admin/spaces"),
		SpaceID:    navigationNullableString("spoofed-space"),
	}, spaces)
	if !ok || globalAdminPage.SpaceID != "" {
		t.Fatalf("system admin global page resolution = %#v, ok=%v", globalAdminPage, ok)
	}
}

func TestNavigationFavoriteFromResultKeepsTaskRouteContext(t *testing.T) {
	now := navigationFavoriteRow{ID: "favorite-1", TargetType: "task", PageKey: nil}
	favorite := navigationFavoriteFromResult(now, types.GlobalSearchResult{
		Type: "task", TargetID: "task-1", Title: "联调", SpaceID: "space-1",
		RequirementID: "requirement-1", RequirementName: "支付改造", CardID: "DEVELOPMENT",
	})
	if favorite.RequirementID != "requirement-1" || favorite.CardID != "DEVELOPMENT" || favorite.RequirementName != "支付改造" {
		t.Fatalf("task route context was lost: %#v", favorite)
	}
}

func TestMatchGlobalSearch(t *testing.T) {
	if !matchGlobalSearch("BUG-12", "bug-12", "登录异常") {
		t.Fatal("expected case-insensitive identifier match")
	}
	if matchGlobalSearch("资源", "项目", "需求") {
		t.Fatal("unexpected unrelated match")
	}
}

func TestSearchTasksUsesPostgresCompatibleOrdering(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sql mock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("create gorm db: %v", err)
	}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT wi.id::text AS id, wi.title,
		       r.id::text AS requirement_id, r.title AS requirement_name, r.requirement_no,
		       COALESCE(rn.node_code, rn.id::text, '') AS card_id,
		       COALESCE(p.id::text, '') AS project_id, COALESCE(p.name, '') AS project_name,
		       COALESCE(s.id::text, '') AS space_id, COALESCE(s.name, '') AS space_name,
		       COALESCE(wi.status, '') AS status,
		       COALESCE(NULLIF(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '') AS priority
		FROM work_items wi`)).
		WithArgs("%联调%", "联调", "%联调%", "联调", "space-1", "联调").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "title", "requirement_id", "requirement_name", "requirement_no", "card_id",
			"project_id", "project_name", "space_id", "space_name", "status", "priority",
		}).AddRow(
			"work-1", "联调搜索接口", "req-1", "全局搜索", "REQ-1", "development",
			"project-1", "研发平台", "space-1", "默认空间", "in_progress", "P1",
		))

	logic := NewGlobalNavigationLogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	items, err := logic.searchTasks("联调", "space-1")
	if err != nil {
		t.Fatalf("search tasks: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %#v, want one task", items)
	}
	item := items[0]
	if item.Type != "task" || item.TargetID != "work-1" || item.RequirementID != "req-1" || item.CardID != "development" || item.SpaceID != "space-1" {
		t.Fatalf("unexpected task result: %#v", item)
	}
	if item.Status != "in_progress" || item.Priority != "P1" {
		t.Fatalf("task presentation fields were lost: %#v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
