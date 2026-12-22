package logic

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

type agentResolveSpaceRepo struct {
	repo.SpaceRepository
	rows       []repo.SpaceRecord
	lastFilter repo.SpaceListFilter
}

func (r *agentResolveSpaceRepo) List(_ context.Context, filter repo.SpaceListFilter) ([]repo.SpaceRecord, int64, error) {
	r.lastFilter = filter
	if filter.SpaceIDs == nil {
		return r.rows, int64(len(r.rows)), nil
	}
	rows := make([]repo.SpaceRecord, 0)
	for _, row := range r.rows {
		if containsAgentID(filter.SpaceIDs, row.ID) {
			rows = append(rows, row)
		}
	}
	return rows, int64(len(rows)), nil
}

type agentResolveProjectRepo struct {
	repo.ProjectRepository
	rows       []repo.ProjectRecord
	lastFilter repo.ProjectListFilter
}

func (r *agentResolveProjectRepo) List(_ context.Context, filter repo.ProjectListFilter) ([]repo.ProjectRecord, error) {
	r.lastFilter = filter
	rows := make([]repo.ProjectRecord, 0)
	for _, row := range r.rows {
		if filter.SpaceID != "" && row.SpaceID != filter.SpaceID {
			continue
		}
		if filter.BusinessIDs != nil {
			visibleByBusiness := containsAgentID(filter.BusinessIDs, row.BusinessID)
			visibleAsCreator := filter.CurrentUserID != "" && row.CreatedBy == filter.CurrentUserID
			if !visibleByBusiness && !visibleAsCreator {
				continue
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

type agentResolveBusinessRepo struct {
	repo.BusinessRepository
	rowsBySpace map[string][]repo.BusinessRecord
	lastFilters []repo.BusinessListFilter
}

func (r *agentResolveBusinessRepo) List(_ context.Context, filter repo.BusinessListFilter) ([]repo.BusinessRecord, int64, error) {
	r.lastFilters = append(r.lastFilters, filter)
	rows := make([]repo.BusinessRecord, 0)
	spaceIDs := filter.SpaceIDs
	if filter.SpaceID != "" {
		spaceIDs = []string{filter.SpaceID}
	}
	for _, spaceID := range spaceIDs {
		for _, row := range r.rowsBySpace[spaceID] {
			if filter.Status != "" && row.Status != filter.Status {
				continue
			}
			if filter.Keyword != "" && !strings.Contains(strings.ToLower(row.Name), strings.ToLower(filter.Keyword)) {
				continue
			}
			if filter.ParentID != nil && row.ParentID != *filter.ParentID {
				continue
			}
			if filter.BusinessIDs != nil && !containsAgentID(filter.BusinessIDs, row.ID) {
				continue
			}
			if row.SpaceID == "" {
				row.SpaceID = spaceID
			}
			rows = append(rows, row)
		}
	}
	return rows, int64(len(rows)), nil
}

func (r *agentResolveBusinessRepo) ListChildrenByParentIDs(context.Context, []string, string) ([]repo.BusinessRecord, error) {
	return nil, nil
}

type agentResolveBugsModel struct {
	model.BugsModel
	rows       []*model.Bugs
	lastFilter model.BugsFilter
	lastLimit  int
}

type agentResolveTemplateRepo struct {
	repo.RequirementTemplateRepository
	rows           []repo.RequirementTemplateSummary
	lastStatus     string
	lastSelectable *bool
}

func (r *agentResolveTemplateRepo) List(_ context.Context, status string, selectable *bool) ([]repo.RequirementTemplateSummary, error) {
	r.lastStatus = status
	r.lastSelectable = nil
	if selectable != nil {
		value := *selectable
		r.lastSelectable = &value
	}
	rows := make([]repo.RequirementTemplateSummary, 0, len(r.rows))
	for _, row := range r.rows {
		if status != "" && row.Status != status {
			continue
		}
		if selectable != nil && row.Selectable != *selectable {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (m *agentResolveBugsModel) FindList(_ context.Context, filter model.BugsFilter, _, limit int) ([]*model.Bugs, int64, error) {
	m.lastFilter = filter
	m.lastLimit = limit
	return m.rows, int64(len(m.rows)), nil
}

func agentResolveProjectNo(value int64) *int64 { return &value }

// The confirmation card resolves business IDs without a space_id. Every ID
// offered by the creation directory must still resolve within visible spaces.
func TestAgentBusinessReferenceResolutionMatchesDirectory(t *testing.T) {
	for _, ids := range [][]string{{"legacy-sec"}, {}} {
		ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_space_ids": []string{"cex"}, "authorized_business_ids": ids,
		})
		businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
			"cex":    {{ID: "legacy-sec", Name: "SEC", Status: "INACTIVE"}, {ID: "new-appsec", Name: "SEC-APPSEC", Status: "ACTIVE"}},
			"hidden": {{ID: "hidden-appsec", Name: "SEC-APPSEC", Status: "ACTIVE"}},
		}}
		l := NewAgentMCPLogic(ctx, &svc.ServiceContext{
			SpaceRepo: &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "cex", Name: "CEX"}, {ID: "hidden", Name: "隐藏空间"}}}, BusinessRepo: businesses,
		})
		listed, err := l.ListBusinesses(&types.AgentBusinessListRequest{SpaceID: agentReferenceString("cex"), BusinessID: agentReferenceString("new-appsec")})
		if err != nil || listed.Total != 1 {
			t.Fatalf("creation choice missing: %+v err=%v", listed, err)
		}
		resolved, err := l.ResolveEntities(&types.AgentEntityResolveRequest{Query: listed.Businesses[0].ID, EntityTypes: []string{"business"}, Limit: 2})
		if err != nil || resolved.Resolution != "resolved" || resolved.Entity == nil || resolved.Entity.ID != "new-appsec" || resolved.Entity.DisplayName != "SEC-APPSEC" || resolved.Entity.Parent.ID != "cex" {
			t.Fatalf("confirmation cannot name a listed ID: business scope=%v result=%+v err=%v", ids, resolved, err)
		}
		if filter := businesses.lastFilters[len(businesses.lastFilters)-1]; filter.BusinessIDs != nil {
			t.Fatalf("confirmation lookup must use the directory space scope: %+v", filter)
		}
		for _, req := range []*types.AgentEntityResolveRequest{
			{Query: "hidden-appsec", EntityTypes: []string{"business"}},
			{Query: "new-appsec", EntityTypes: []string{"business"}, SpaceID: "hidden"},
		} {
			got, err := l.ResolveEntities(req)
			if err != nil || got.Resolution != "not_found" || len(got.Candidates) != 0 {
				t.Fatalf("inaccessible space leaked: result=%+v err=%v", got, err)
			}
		}
	}
}

func TestAgentBusinessReferenceResolutionDeniesEmptySpaceScope(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{}, "authorized_business_ids": []string{"legacy-sec"},
	})
	businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{"cex": {{ID: "legacy-sec", Name: "SEC"}}}}
	l := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo: &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "cex"}}}, BusinessRepo: businesses,
	})
	got, err := l.ResolveEntities(&types.AgentEntityResolveRequest{Query: "legacy-sec", EntityTypes: []string{"business"}})
	if err != nil || got.Resolution != "not_found" || len(businesses.lastFilters) != 0 {
		t.Fatalf("empty visible-space scope escaped: result=%+v filters=%+v err=%v", got, businesses.lastFilters, err)
	}
}

func TestResolveEntitiesSupportsNamedLookupTypesWithinPermissionScope(t *testing.T) {
	spaces := &agentResolveSpaceRepo{rows: []repo.SpaceRecord{
		{ID: "space-1", Name: "研发空间", Status: "ACTIVE"},
		{ID: "space-hidden", Name: "隐藏空间", Status: "ACTIVE"},
	}}
	projects := &agentResolveProjectRepo{rows: []repo.ProjectRecord{
		{ID: "project-1", ProjectKey: "AGENT", Name: "Agent 项目", SpaceID: "space-1", SpaceName: "研发空间", BusinessID: "business-1"},
		{ID: "project-hidden", Name: "隐藏项目", SpaceID: "space-hidden", BusinessID: "business-hidden"},
	}}
	businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
		"space-1":      {{ID: "business-1", Name: "Agent 业务线", Status: "ACTIVE"}},
		"space-hidden": {{ID: "business-hidden", Name: "隐藏业务线", Status: "ACTIVE"}},
	}}
	bugs := &agentResolveBugsModel{rows: []*model.Bugs{{
		Id: "bug-1", BugNo: "BUG-101", Title: "Agent 登录失败", Status: "new",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	}}}
	templates := &agentResolveTemplateRepo{rows: []repo.RequirementTemplateSummary{
		{ID: "template-1", TemplateKey: "standard", Name: "标准研发模板", Version: 3, Status: "PUBLISHED", Selectable: true},
		{ID: "template-draft", TemplateKey: "draft", Name: "草稿模板", Version: 1, Status: "DRAFT"},
	}}
	permissionData := map[string]interface{}{
		"authorized_space_ids":    []string{"space-1"},
		"authorized_business_ids": []string{"business-1"},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissionData)
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo: spaces, ProjectRepo: projects, BusinessRepo: businesses,
		ModelStores: svc.ModelStores{BugsModel: bugs, RequirementTemplateRepo: templates},
	})

	tests := []struct {
		query      string
		entityType string
		wantID     string
	}{
		{"研发空间", "space", "space-1"},
		{"Agent 项目", "project", "project-1"},
		{"Agent 业务线", "business", "business-1"},
		{"BUG-101", "bug", "bug-1"},
		{"standard", "template", "template-1"},
	}
	for _, test := range tests {
		result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
			Query: test.query, EntityTypes: []string{test.entityType},
		})
		if err != nil {
			t.Fatalf("%s resolve error: %v", test.entityType, err)
		}
		if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != test.wantID {
			t.Fatalf("%s result=%+v", test.entityType, result)
		}
		if test.entityType == "bug" {
			if result.Entity.CurrentStatus != types.BugStatusNew ||
				strings.Join(result.Entity.AllowedNextStatuses, ",") != "handling,resolved,suspended" {
				t.Fatalf("bug status context=%+v", result.Entity)
			}
		}
	}

	// Business references use the creation directory's visible-space scope.
	// Re-run space lookup to assert its direct visibility filter separately.
	_, _ = logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "研发空间", EntityTypes: []string{"space"}})
	if len(spaces.lastFilter.SpaceIDs) != 1 || spaces.lastFilter.SpaceIDs[0] != "space-1" {
		t.Fatalf("space filter=%+v", spaces.lastFilter)
	}
	if len(projects.lastFilter.BusinessIDs) != 1 || projects.lastFilter.BusinessIDs[0] != "business-1" {
		t.Fatalf("project filter=%+v", projects.lastFilter)
	}
	if projects.lastFilter.CurrentUserID != "user-1" {
		t.Fatalf("project current user=%q", projects.lastFilter.CurrentUserID)
	}
	if len(businesses.lastFilters) != 1 ||
		len(businesses.lastFilters[0].SpaceIDs) != 1 ||
		businesses.lastFilters[0].SpaceIDs[0] != "space-1" ||
		businesses.lastFilters[0].ResolveQuery != "agent 业务线" {
		t.Fatalf("business filters=%+v", businesses.lastFilters)
	}
	if bugs.lastFilter.CurrentUserID != "user-1" || bugs.lastFilter.ResolveQuery != "BUG-101" || len(bugs.lastFilter.BusinessIDs) != 1 || bugs.lastLimit != agentEntityResolveDefaultLimit {
		t.Fatalf("bug filter=%+v limit=%d", bugs.lastFilter, bugs.lastLimit)
	}
	if templates.lastStatus != "PUBLISHED" {
		t.Fatalf("template status=%q", templates.lastStatus)
	}
	if templates.lastSelectable == nil || !*templates.lastSelectable {
		t.Fatalf("template selectable=%v", templates.lastSelectable)
	}
}

func TestResolveAgentProjectMatchesDisplayedNumberAndCreatorVisibility(t *testing.T) {
	projects := &agentResolveProjectRepo{rows: []repo.ProjectRecord{{
		ID: "project-472", ProjectNo: agentResolveProjectNo(472), Name: "snow的Agent的开发",
		SpaceID: "space-sally02", SpaceName: "sally02", BusinessID: "business-outside",
		CreatedBy: "user-1",
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ProjectRepo: projects})

	for _, query := range []string{"PRJ-0472", "snow的Agent的开发"} {
		result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
			Query: query, EntityTypes: []string{"project"}, SpaceID: "space-sally02",
		})
		if err != nil {
			t.Fatalf("query %q resolve error: %v", query, err)
		}
		if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "project-472" {
			t.Fatalf("query %q result=%+v", query, result)
		}
		if result.Entity.SecondaryText != "PRJ-0472" {
			t.Fatalf("query %q secondary text=%q", query, result.Entity.SecondaryText)
		}
	}
	if projects.lastFilter.CurrentUserID != "user-1" {
		t.Fatalf("current user=%q", projects.lastFilter.CurrentUserID)
	}
	if projects.lastFilter.BusinessIDs == nil || len(projects.lastFilter.BusinessIDs) != 0 {
		t.Fatalf("business scope=%v", projects.lastFilter.BusinessIDs)
	}
}

func TestResolveAgentProjectsUsesDirectSQLPath(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logicSvc.svcCtx.ProjectRepo = nil
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"business-1"},
		"authorized_space_ids":    []string{"space-1"},
	})
	logicSvc.ctx = ctx

	mock.ExpectQuery(`(?is)select p\.id, p\.project_key, p\.project_code, p\.name, p\.status, p\.space_id, s\.name AS space_name, p\.project_no,.*coalesce\('PRJ-' \|\| lpad\(p\.project_no::text, 4, '0'\), ''\).*from projects AS p.*left join spaces s.*p\.deleted_at IS NULL.*p\.space_id = \$\d+.*p\.id::text ILIKE \$\d+.*p\.project_key ILIKE \$\d+.*p\.name ILIKE \$\d+.*project_business pb_auth.*project_members pm_auth_part.*project_members pm_auth_watch.*order by match_rank desc,lower\(p\.name\) asc,p\.id asc LIMIT \$\d+`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "project_key", "project_code", "name", "status", "space_id", "space_name", "project_no"}).
			AddRow("project-472", "AGENT", "PRJ-CODE", "snow的Agent的开发", "DOING", "space-1", "研发空间", 472))

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "PRJ-0472", EntityTypes: []string{"project"}, SpaceID: "space-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "project-472" {
		t.Fatalf("result=%+v", result)
	}
	if result.Entity.SecondaryText != "PRJ-0472" || result.Entity.Parent == nil || result.Entity.Parent.ID != "space-1" {
		t.Fatalf("entity=%+v", result.Entity)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResolveAgentUsersUsesDirectSQLPath(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)select u\.id, u\.user_key, u\.username, u\.department,.*from users AS u.*u\.deleted_at IS NULL.*u\.status = \$\d+.*u\.user_key ILIKE \$\d+.*u\.username ILIKE \$\d+.*order by match_rank desc,lower\(u\.username\) asc,u\.id asc LIMIT \$\d+`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_key", "username", "department"}).
			AddRow("user-1", "li.ming", "李明", "研发"))

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "李明", EntityTypes: []string{"user"}, SpaceID: "space-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "user-1" {
		t.Fatalf("result=%+v", result)
	}
	if result.Entity.SecondaryText != "研发" || result.Entity.Parent == nil || result.Entity.Parent.ID != "space-1" {
		t.Fatalf("entity=%+v", result.Entity)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResolveEntitiesDoesNotExposeDraftTemplates(t *testing.T) {
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementTemplateRepo: &agentResolveTemplateRepo{rows: []repo.RequirementTemplateSummary{
			{ID: "template-draft", TemplateKey: "draft", Name: "草稿模板", Version: 1, Status: "DRAFT"},
		}}},
	})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "草稿", EntityTypes: []string{"template"}})
	if err != nil {
		t.Fatalf("template resolve error: %v", err)
	}
	if result.Resolution != "not_found" || len(result.Candidates) != 0 {
		t.Fatalf("template result=%+v", result)
	}
}

func TestResolveEntitiesRejectsNewEntityTypesOutsideScope(t *testing.T) {
	permissionData := map[string]interface{}{
		"authorized_space_ids":    []string{},
		"authorized_business_ids": []string{},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissionData)
	spaces := &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "space-hidden", Name: "隐藏空间"}}}
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo:   spaces,
		ProjectRepo: &agentResolveProjectRepo{rows: []repo.ProjectRecord{{ID: "project-hidden", Name: "隐藏项目"}}},
		BusinessRepo: &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
			"space-hidden": {{ID: "business-hidden", Name: "隐藏业务线"}},
		}},
	})

	for _, entityType := range []string{"space", "project", "business"} {
		result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "隐藏", EntityTypes: []string{entityType}})
		if err != nil {
			t.Fatalf("%s resolve error: %v", entityType, err)
		}
		if result.Resolution != "not_found" || len(result.Candidates) != 0 {
			t.Fatalf("%s result=%+v", entityType, result)
		}
	}
}
