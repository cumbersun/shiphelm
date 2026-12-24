package logic

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

type agentProjectListRepo struct {
	repo.ProjectRepository
	rows       []repo.ProjectRecord
	lastFilter repo.ProjectListFilter
}

type agentProjectListBusinessRepo struct {
	repo.BusinessRepository
	rows []repo.BusinessRecord
}

func (r *agentProjectListBusinessRepo) List(_ context.Context, _ repo.BusinessListFilter) ([]repo.BusinessRecord, int64, error) {
	return append([]repo.BusinessRecord(nil), r.rows...), int64(len(r.rows)), nil
}

type agentProjectListBusinessLinkRepo struct {
	repo.BusinessLinkRepository
	rows map[string][]string
}

func (r *agentProjectListBusinessLinkRepo) BatchGetProjectBusinessIDs(_ context.Context, projectIDs []string) (map[string][]string, error) {
	result := make(map[string][]string, len(projectIDs))
	for _, projectID := range projectIDs {
		result[projectID] = append([]string(nil), r.rows[projectID]...)
	}
	return result, nil
}

func (r *agentProjectListRepo) List(_ context.Context, filter repo.ProjectListFilter) ([]repo.ProjectRecord, error) {
	r.lastFilter = filter
	return append([]repo.ProjectRecord(nil), r.rows...), nil
}

func agentProjectListString(value string) *string { return &value }

func TestNormalizeAgentProjectListRequestRejectsInvalidFilters(t *testing.T) {
	invalid := []*types.AgentProjectListRequest{
		{View: agentProjectListString("")},
		{View: agentProjectListString("mine")},
		{Statuses: []string{}},
		{Statuses: []string{"blocked"}},
		{Priorities: []string{"P9"}},
		{Name: agentProjectListString("")},
	}
	for _, request := range invalid {
		if _, err := normalizeAgentProjectListRequest(request); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("request=%+v err=%v", request, err)
		}
	}
}

func TestSearchProjectsReturnsVisibleFixedProjectionWithCombinedFilters(t *testing.T) {
	baseTime := time.Date(2026, 7, 17, 1, 0, 0, 0, time.UTC)
	projectRepo := &agentProjectListRepo{rows: []repo.ProjectRecord{
		{
			ID: "project-1", ProjectKey: "AICP", ProjectCode: "PRJ-0001", Name: "Codrive 工作台",
			Status: "DOING", Priority: "P0", ProjectType: "business", SpaceID: "space-1", SpaceName: "研发空间",
			BusinessID: "business-1", BusinessName: "发起业务线", LeadBusinessID: "business-2", OwnerUserID: "user-1",
			PlannedDeliveryDate: "2026-07-31", UpdatedAt: baseTime.Add(time.Hour),
		},
		{
			ID: "project-2", ProjectKey: "OTHER", Name: "其他项目", Status: "DONE", Priority: "P2",
			SpaceID: "space-1", SpaceName: "研发空间", UpdatedAt: baseTime,
		},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"business-1", "business-2"},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		ProjectRepo: projectRepo,
		BusinessRepo: &agentProjectListBusinessRepo{rows: []repo.BusinessRecord{
			{ID: "business-1", Name: "发起业务线"},
			{ID: "business-2", Name: "支付业务线"},
			{ID: "business-3", Name: "协作业务线"},
		}},
		BusinessLinkRepo: &agentProjectListBusinessLinkRepo{rows: map[string][]string{
			"project-1": {"business-1", "business-2", "business-3"},
		}},
	})

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
		View: agentProjectListString("participating"), Statuses: []string{"in_progress"}, Priorities: []string{"P0"},
		Name: agentProjectListString("CODRIVE"), ProjectID: agentProjectListString("project-1"),
		SpaceID: agentProjectListString("space-1"), BusinessID: agentProjectListString("business-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Projects) != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Projects[0]
	if item.Status != "in_progress" || item.Business == nil || item.Business.ID != "business-1" || item.OwnerUserID == nil || *item.OwnerUserID != "user-1" {
		t.Fatalf("item=%+v", item)
	}
	if item.InitiatingBusiness == nil || item.InitiatingBusiness.Name != "发起业务线" || item.LeadBusiness == nil || item.LeadBusiness.Name != "支付业务线" {
		t.Fatalf("business projection=%+v", item)
	}
	if len(item.CollaborationBusinesses) != 1 || item.CollaborationBusinesses[0].ID != "business-3" || item.CollaborationBusinesses[0].Name != "协作业务线" {
		t.Fatalf("collaboration businesses=%+v", item.CollaborationBusinesses)
	}
	if projectRepo.lastFilter.View != "participating" || projectRepo.lastFilter.CurrentUserID != "viewer-1" || projectRepo.lastFilter.SpaceID != "space-1" {
		t.Fatalf("filter=%+v", projectRepo.lastFilter)
	}
	if len(projectRepo.lastFilter.BusinessIDs) != 1 || projectRepo.lastFilter.BusinessIDs[0] != "business-1" {
		t.Fatalf("business scope=%v", projectRepo.lastFilter.BusinessIDs)
	}
}

func TestSearchProjectsReturnsEmptyOutsideBusinessScope(t *testing.T) {
	projectRepo := &agentProjectListRepo{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"business-1"},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ProjectRepo: projectRepo})

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
		BusinessID: agentProjectListString("business-hidden"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 0 || len(result.Projects) != 0 {
		t.Fatalf("result=%+v", result)
	}
}

func TestSearchProjectsKeepsCreatorVisibilityWhenBusinessScopeIsEmpty(t *testing.T) {
	projectRepo := &agentProjectListRepo{rows: []repo.ProjectRecord{{
		ID: "project-created", Name: "我创建的项目", CreatedBy: "viewer-1",
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ProjectRepo: projectRepo})

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Projects) != 1 || result.Projects[0].ID != "project-created" {
		t.Fatalf("result=%+v", result)
	}
	if projectRepo.lastFilter.CurrentUserID != "viewer-1" {
		t.Fatalf("current user=%q", projectRepo.lastFilter.CurrentUserID)
	}
	if projectRepo.lastFilter.BusinessIDs == nil || len(projectRepo.lastFilter.BusinessIDs) != 0 {
		t.Fatalf("business scope=%v", projectRepo.lastFilter.BusinessIDs)
	}
}

func TestSearchProjectsDirectPathPushesFiltersIntoSQL(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logicSvc.svcCtx.ProjectRepo = nil
	logicSvc.svcCtx.BusinessRepo = &agentProjectListBusinessRepo{rows: []repo.BusinessRecord{
		{ID: "business-1", Name: "发起业务线"},
		{ID: "business-2", Name: "主导业务线"},
		{ID: "business-3", Name: "协作业务线"},
	}}
	logicSvc.svcCtx.BusinessLinkRepo = &agentProjectListBusinessLinkRepo{rows: map[string][]string{
		"project-1": {"business-1", "business-2", "business-3"},
	}}

	mock.ExpectQuery(`(?is)select p\.id, p\.project_key, p\.project_code, p\.name, p\.status, p\.priority, p\.project_type,.*from projects AS p.*p\.space_id = \$1.*p\.id = \$2.*upper\(trim\(p\.status\)\) IN.*p\.priority IN.*p\.name ILIKE.*project_members pmv.*pmv\.member_type IN \('PARTICIPANT', 'OWNER'\).*order by p\.updated_at DESC, p\.id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "project_key", "project_code", "name", "status", "priority", "project_type", "space_id", "space_name", "business_id", "business_name", "lead_business_id", "owner_user_id", "planned_delivery_date", "updated_at"}).
			AddRow("project-1", "AICP", "PRJ-0001", "Codrive 工作台", "DOING", "P0", "business", "space-1", "研发空间", "business-1", "发起业务线", "business-2", "user-1", time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 7, 17, 2, 0, 0, 0, time.UTC)))

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
		View: agentProjectListString("participating"), Statuses: []string{"in_progress"}, Priorities: []string{"P0"},
		Name: agentProjectListString("codrive"), ProjectID: agentProjectListString("project-1"), SpaceID: agentProjectListString("space-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Projects) != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Projects[0]
	if item.ID != "project-1" || item.Status != "in_progress" || item.ProjectCode != "PRJ-0001" || item.Space.ID != "space-1" {
		t.Fatalf("item=%+v", item)
	}
	if item.Business == nil || item.Business.ID != "business-1" || item.OwnerUserID == nil || *item.OwnerUserID != "user-1" {
		t.Fatalf("item=%+v", item)
	}
	if item.InitiatingBusiness == nil || item.InitiatingBusiness.Name != "发起业务线" || item.LeadBusiness == nil || item.LeadBusiness.Name != "主导业务线" {
		t.Fatalf("business projection=%+v", item)
	}
	if len(item.CollaborationBusinesses) != 1 || item.CollaborationBusinesses[0].ID != "business-3" || item.CollaborationBusinesses[0].Name != "协作业务线" {
		t.Fatalf("collaboration businesses=%+v", item.CollaborationBusinesses)
	}
	if item.PlannedDeliveryDate == nil || *item.PlannedDeliveryDate != "2026-07-31" {
		t.Fatalf("item=%+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// ---- REQ-9603：创建时间 / 健康度 / 关键词筛选与排序 ----

func TestNormalizeAgentProjectListRequestRejectsInvalidReq9603Filters(t *testing.T) {
	invalid := map[string]*types.AgentProjectListRequest{
		"created_from not a date":   {CreatedFrom: agentProjectListString("last week")},
		"created_to wrong format":   {CreatedTo: agentProjectListString("2026/11/30")},
		"created_from empty":        {CreatedFrom: agentProjectListString("")},
		"range reversed":            {CreatedFrom: agentProjectListString("2026-11-30"), CreatedTo: agentProjectListString("2026-11-16")},
		"health_statuses empty":     {HealthStatuses: []string{}},
		"health status not a key":   {HealthStatuses: []string{"存在风险"}},
		"health status sql payload": {HealthStatuses: []string{"at_risk') OR 1=1 --"}},
		"keyword empty":             {Keyword: agentProjectListString(" ")},
		"sort unsupported":          {Sort: agentProjectListString("name")},
	}
	for name, request := range invalid {
		if _, err := normalizeAgentProjectListRequest(request); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("%s: err=%v, want ErrAgentValidation", name, err)
		}
	}
}

func TestNormalizeAgentProjectListRequestAcceptsReq9603Filters(t *testing.T) {
	normalized, err := normalizeAgentProjectListRequest(&types.AgentProjectListRequest{
		CreatedFrom: agentProjectListString(" 2026-11-16 "), CreatedTo: agentProjectListString("2026-11-30"),
		HealthStatuses: []string{"AT_RISK", "off_track", "at_risk"},
		Keyword:        agentProjectListString(" 安全 "), Sort: agentProjectListString("CREATED_AT"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if normalized.CreatedFrom != "2026-11-16" || normalized.CreatedTo != "2026-11-30" {
		t.Fatalf("dates=%q..%q", normalized.CreatedFrom, normalized.CreatedTo)
	}
	if len(normalized.HealthStatuses) != 2 || normalized.HealthStatuses[0] != "at_risk" || normalized.HealthStatuses[1] != "off_track" {
		t.Fatalf("health=%v", normalized.HealthStatuses)
	}
	if normalized.Keyword != "安全" || normalized.Sort != "created_at" {
		t.Fatalf("keyword=%q sort=%q", normalized.Keyword, normalized.Sort)
	}
	// 不传 sort 时默认行为必须不变。
	defaults, err := normalizeAgentProjectListRequest(&types.AgentProjectListRequest{})
	if err != nil || defaults.Sort != "updated_at" {
		t.Fatalf("default sort=%q err=%v", defaults.Sort, err)
	}
}

// SQL 形状断言：纯函数单测全绿挡不住运行时的列名/类型错误，
// 这里把每个新筛选落到 SQL 里的样子钉住，并确认可见性条件没有被新筛选挤掉。
func TestSearchProjectsDirectPathPushesReq9603FiltersIntoSQL(t *testing.T) {
	base, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	base.svcCtx.ProjectRepo = nil
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"business-1"},
	})
	logicSvc := NewAgentMCPLogic(ctx, base.svcCtx)

	expectAgentProjectHealthStatusEnum(mock)
	createdAt := time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)
	longDescription := strings.Repeat("安", 250)
	mock.ExpectQuery(`(?is)select p\.id,.*p\.created_at, COALESCE\(NULLIF\(lower\(trim\(p\.health_status\)\), ''\), 'normal'\) AS health_status, p\.benefit_achievement, p\.description.*from projects AS p.*` +
		`p\.name ILIKE \$\d+ ESCAPE '~' OR p\.description ILIKE \$\d+ ESCAPE '~'\s+OR p\.background ILIKE \$\d+ ESCAPE '~' OR p\.business_goal ILIKE \$\d+ ESCAPE '~'.*` +
		`COALESCE\(NULLIF\(lower\(trim\(p\.health_status\)\), ''\), 'normal'\) IN \(\$\d+,\$\d+\).*` +
		`\(p\.created_at AT TIME ZONE 'Asia/Shanghai'\)::date >= \$\d+::date.*` +
		`\(p\.created_at AT TIME ZONE 'Asia/Shanghai'\)::date <= \$\d+::date.*` +
		`p\.business_id IN \(\$\d+\).*project_business pb_auth.*p\.created_by = \$\d+.*pm_auth_part.*pm_auth_watch.*` +
		`order by p\.created_at DESC, p\.id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "project_key", "name", "status", "updated_at", "created_at", "health_status", "benefit_achievement", "description"}).
			AddRow("project-1", "SEC", "安全加固", "executing", createdAt, createdAt, "at_risk", "meet_expectation", longDescription))

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
		Keyword: agentProjectListString("安_全%"), HealthStatuses: []string{"at_risk", "off_track"},
		CreatedFrom: agentProjectListString("2026-11-16"), CreatedTo: agentProjectListString("2026-11-30"),
		Sort: agentProjectListString("created_at"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Projects[0]
	if item.HealthStatus != "at_risk" || item.BenefitAchievement != "meet_expectation" || item.CreatedAt != types.FormatTime(createdAt) {
		t.Fatalf("item=%+v", item)
	}
	if got := []rune(item.Description); len(got) != agentProjectListDescriptionRunes+1 || got[len(got)-1] != '…' {
		t.Fatalf("description excerpt runes=%d", len(got))
	}
}

// 不带任何新筛选时，SQL 里不能出现新条件，排序仍是 updated_at——老调用方行为不变。
func TestSearchProjectsDirectPathLeavesDefaultQueryUnfiltered(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logicSvc.svcCtx.ProjectRepo = nil
	mock.ExpectQuery(`(?is)select p\.id,.*from projects AS p.*where p\.deleted_at IS NULL order by p\.updated_at DESC, p\.id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "project_key", "name", "status", "updated_at", "health_status"}).
			AddRow("project-1", "AICP", "Codrive", "executing", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), "normal"))
	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.Projects[0].HealthStatus != "normal" || result.Projects[0].CreatedAt != "" {
		t.Fatalf("result=%+v", result.Projects)
	}
}

// 无直连库时的回落路径必须给出与 SQL 路径相同的筛选语义，否则同一问法两种部署两个答案。
func TestSearchProjectsFallbackPathAppliesReq9603Filters(t *testing.T) {
	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	projectRepo := &agentProjectListRepo{rows: []repo.ProjectRecord{
		// 上海时间 11-16 00:30，UTC 还是 11-15：按上海自然日应该算在区间内。
		{ID: "edge-in", Name: "安全加固", HealthStatus: "at_risk", SpaceID: "space-1",
			CreatedAt: time.Date(2026, 11, 16, 0, 30, 0, 0, shanghai), UpdatedAt: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)},
		{ID: "newer", Name: "支付重构", Description: "涉及资金安全评审", HealthStatus: "OFF_TRACK", SpaceID: "space-1", BenefitAchievement: "below_expectation",
			CreatedAt: time.Date(2026, 11, 25, 9, 0, 0, 0, shanghai), UpdatedAt: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)},
		{ID: "too-old", Name: "安全基线", HealthStatus: "at_risk", SpaceID: "space-1",
			CreatedAt: time.Date(2026, 11, 15, 23, 59, 0, 0, shanghai)},
		{ID: "healthy", Name: "安全月报", HealthStatus: "", SpaceID: "space-1",
			CreatedAt: time.Date(2026, 11, 20, 9, 0, 0, 0, shanghai)},
		{ID: "off-topic", Name: "增长实验", HealthStatus: "at_risk", SpaceID: "space-1",
			CreatedAt: time.Date(2026, 11, 20, 9, 0, 0, 0, shanghai)},
	}}
	logicSvc := NewAgentMCPLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1"), &svc.ServiceContext{ProjectRepo: projectRepo})

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
		Keyword: agentProjectListString("安全"), HealthStatuses: []string{"at_risk", "off_track"},
		CreatedFrom: agentProjectListString("2026-11-16"), CreatedTo: agentProjectListString("2026-11-30"),
		Sort: agentProjectListString("created_at"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 2 || result.Projects[0].ID != "newer" || result.Projects[1].ID != "edge-in" {
		t.Fatalf("projects=%+v", result.Projects)
	}
	if result.Projects[0].HealthStatus != "off_track" || result.Projects[0].BenefitAchievement != "below_expectation" || result.Projects[0].Description != "涉及资金安全评审" {
		t.Fatalf("projection=%+v", result.Projects[0])
	}

	// 健康度为空的项目按 normal 计：筛 normal 要能筛到它。
	normal, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{HealthStatuses: []string{"normal"}})
	if err != nil {
		t.Fatal(err)
	}
	if normal.Total != 1 || normal.Projects[0].ID != "healthy" || normal.Projects[0].HealthStatus != "normal" {
		t.Fatalf("normal=%+v", normal.Projects)
	}
}

func expectAgentProjectHealthStatusEnum(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`(?is)select .* from "public"\."enum_configs" where entity_type = \$1 and field_key in \(\$2\) and active = true`).
		WithArgs("project", "healthStatus").
		WillReturnRows(sqlmock.NewRows([]string{"entity_type", "field_key", "item_key", "cn_value", "en_value", "sort_order", "active", "is_default"}).
			AddRow("project", "healthStatus", "normal", "进展正常", "Normal", 1, true, true).
			AddRow("project", "healthStatus", "at_risk", "存在风险", "At risk", 2, true, false).
			AddRow("project", "healthStatus", "off_track", "进展偏离", "Off track", 3, true, false))
}

// 拼错的健康度不能静默筛出空集（模型会据此回答"没有存在风险的项目"），
// 要在打项目表之前就拒绝，并把配置里在用的取值告诉调用方。
func TestSearchProjectsRejectsHealthStatusOutsideConfiguredEnum(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logicSvc.svcCtx.ProjectRepo = nil
	expectAgentProjectHealthStatusEnum(mock)

	_, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{HealthStatuses: []string{"risky"}})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v, want ErrAgentValidation", err)
	}
	if !strings.Contains(err.Error(), "at_risk, normal, off_track") {
		t.Fatalf("error should list supported values: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// ---- REQ-9603：查询范围（当前空间 / 有权限的全部空间）----

func agentProjectScopeTestLogic(pipedSpace string, permission map[string]interface{}, rows []repo.ProjectRecord) (*AgentMCPLogic, *agentProjectListRepo) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	if pipedSpace != "" {
		ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, pipedSpace)
	}
	if permission != nil {
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permission)
	}
	projectRepo := &agentProjectListRepo{rows: rows}
	return NewAgentMCPLogic(ctx, &svc.ServiceContext{ProjectRepo: projectRepo}), projectRepo
}

func agentProjectScopeRows() []repo.ProjectRecord {
	return []repo.ProjectRecord{
		{ID: "here-risk", Name: "当前空间-有风险", HealthStatus: "at_risk", SpaceID: "space-here", CreatedBy: "viewer-1"},
		{ID: "there-risk", Name: "别的空间-有风险", HealthStatus: "off_track", SpaceID: "space-there", CreatedBy: "viewer-1"},
		{ID: "hidden-risk", Name: "无权限空间-有风险", HealthStatus: "at_risk", SpaceID: "space-hidden", CreatedBy: "viewer-1"},
		{ID: "here-fine", Name: "当前空间-正常", HealthStatus: "normal", SpaceID: "space-here", CreatedBy: "viewer-1"},
	}
}

// PMO 定的口径：最近新增 / 存在风险 / 主题关键词这三类默认跨空间；其余查询默认当前空间。
func TestSearchProjectsDefaultSpaceScopeDependsOnQueryType(t *testing.T) {
	cases := []struct {
		name      string
		request   *types.AgentProjectListRequest
		wantSpace string
		wantScope string
	}{
		{"no filter stays in the page space", &types.AgentProjectListRequest{}, "space-here", "space"},
		{"status filter stays in the page space", &types.AgentProjectListRequest{Statuses: []string{"in_progress"}}, "space-here", "space"},
		{"name filter stays in the page space", &types.AgentProjectListRequest{Name: agentProjectListString("风险")}, "space-here", "space"},
		{"health filter goes cross-space", &types.AgentProjectListRequest{HealthStatuses: []string{"at_risk"}}, "", "all"},
		{"keyword goes cross-space", &types.AgentProjectListRequest{Keyword: agentProjectListString("风险")}, "", "all"},
		{"created_from goes cross-space", &types.AgentProjectListRequest{CreatedFrom: agentProjectListString("2026-11-16")}, "", "all"},
		{"created_to goes cross-space", &types.AgentProjectListRequest{CreatedTo: agentProjectListString("2026-11-30")}, "", "all"},
		{"project_id lookup is never narrowed", &types.AgentProjectListRequest{ProjectID: agentProjectListString("there-risk")}, "", "all"},
		{"explicit current overrides the cross-space default", &types.AgentProjectListRequest{
			HealthStatuses: []string{"at_risk"}, SpaceScope: agentProjectListString("current")}, "space-here", "space"},
		{"explicit all overrides the page-space default", &types.AgentProjectListRequest{SpaceScope: agentProjectListString("ALL")}, "", "all"},
		{"a named space always wins", &types.AgentProjectListRequest{
			HealthStatuses: []string{"at_risk"}, SpaceID: agentProjectListString("space-there")}, "space-there", "space"},
		{"an empty space_id means not given", &types.AgentProjectListRequest{
			HealthStatuses: []string{"at_risk"}, SpaceID: agentProjectListString(" ")}, "", "all"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logicSvc, projectRepo := agentProjectScopeTestLogic("space-here", nil, agentProjectScopeRows())
			result, err := logicSvc.SearchProjects(tc.request)
			if err != nil {
				t.Fatal(err)
			}
			if projectRepo.lastFilter.SpaceID != tc.wantSpace {
				t.Fatalf("queried space=%q, want %q", projectRepo.lastFilter.SpaceID, tc.wantSpace)
			}
			if result.SpaceScope != tc.wantScope {
				t.Fatalf("space_scope=%q, want %q", result.SpaceScope, tc.wantScope)
			}
		})
	}
}

func TestNormalizeAgentProjectListRequestRejectsInvalidSpaceScope(t *testing.T) {
	invalid := map[string]*types.AgentProjectListRequest{
		"unknown scope":             {SpaceScope: agentProjectListString("mine")},
		"empty scope":               {SpaceScope: agentProjectListString(" ")},
		"all combined with a space": {SpaceScope: agentProjectListString("all"), SpaceID: agentProjectListString("space-1")},
	}
	for name, request := range invalid {
		if _, err := normalizeAgentProjectListRequest(request); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("%s: err=%v, want ErrAgentValidation", name, err)
		}
	}
}

// 明确要"当前空间"却没有页面空间（Lark、通用 MCP 客户端）：报错，不悄悄退成跨空间。
func TestSearchProjectsCurrentScopeWithoutPageSpaceIsAnError(t *testing.T) {
	logicSvc, projectRepo := agentProjectScopeTestLogic("", nil, agentProjectScopeRows())
	_, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{SpaceScope: agentProjectListString("current")})
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "space_id") {
		t.Fatalf("err=%v, want a validation error pointing at space_id", err)
	}
	if projectRepo.lastFilter.CurrentUserID != "" {
		t.Fatal("the repository must not be queried")
	}
	// 没说范围、又没有页面空间：沿用原行为（跨空间），不报错。
	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{})
	if err != nil || result.SpaceScope != "all" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

// 跨空间查询只落在有权限的空间里，与页面不带 spaceId 的项目列表同口径；系统管理员不限。
func TestSearchProjectsCrossSpaceIsLimitedToAuthorizedSpaces(t *testing.T) {
	risk := &types.AgentProjectListRequest{HealthStatuses: []string{"at_risk", "off_track"}}
	ids := func(result *types.AgentProjectListResponse) string {
		out := make([]string, 0, len(result.Projects))
		for _, project := range result.Projects {
			out = append(out, project.ID)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}

	member, _ := agentProjectScopeTestLogic("space-here", map[string]interface{}{
		"authorized_space_ids": []string{"space-here", "space-there"},
	}, agentProjectScopeRows())
	result, err := member.SearchProjects(risk)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(result); got != "here-risk,there-risk" || result.SpaceScope != "all" {
		t.Fatalf("member sees %q scope=%q", got, result.SpaceScope)
	}

	admin, _ := agentProjectScopeTestLogic("space-here", map[string]interface{}{
		"is_system_admin": true, "authorized_space_ids": []string{"space-here"},
	}, agentProjectScopeRows())
	result, err = admin.SearchProjects(risk)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(result); got != "here-risk,hidden-risk,there-risk" {
		t.Fatalf("admin sees %q", got)
	}

	// 清单存在但为空 = 一个空间都没有权限：返回空，且不打库。
	nobody, nobodyRepo := agentProjectScopeTestLogic("", map[string]interface{}{"authorized_space_ids": []string{}}, agentProjectScopeRows())
	result, err = nobody.SearchProjects(risk)
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 0 || result.SpaceScope != "all" || nobodyRepo.lastFilter.CurrentUserID != "" {
		t.Fatalf("no-access result=%+v filter=%+v", result, nobodyRepo.lastFilter)
	}

	// 权限数据里根本没有这份清单（请求没经过空间范围计算）：沿用原行为，不把"没算"当成"没有"。
	legacy, _ := agentProjectScopeTestLogic("", map[string]interface{}{"authorized_business_ids": []string{"b-1"}}, agentProjectScopeRows())
	result, err = legacy.SearchProjects(risk)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(result); got != "here-risk,hidden-risk,there-risk" {
		t.Fatalf("legacy sees %q", got)
	}
}

// SQL 形状：跨空间时带有权限空间的 IN 条件、不带单空间等值条件。
func TestSearchProjectsDirectPathRestrictsCrossSpaceQueryInSQL(t *testing.T) {
	base, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	base.svcCtx.ProjectRepo = nil
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, "space-here")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-here", "space-there"},
	})
	logicSvc := NewAgentMCPLogic(ctx, base.svcCtx)

	mock.ExpectQuery(`(?is)select p\.id,.*from projects AS p.*where p\.deleted_at IS NULL AND p\.space_id::text IN \(\$1,\$2\) AND \(\(p\.name ILIKE.*order by p\.updated_at DESC`).
		WithArgs("space-here", "space-there", "%安全%", "%安全%", "%安全%", "%安全%", "viewer-1", "viewer-1", "viewer-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "status", "space_id", "space_name", "updated_at"}).
			AddRow("there-1", "安全加固", "executing", "space-there", "别的空间", time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)))

	result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{Keyword: agentProjectListString("安全")})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if result.SpaceScope != "all" || result.Total != 1 || result.Projects[0].Space == nil || result.Projects[0].Space.Name != "别的空间" {
		t.Fatalf("result=%+v", result)
	}

	// 点名当前空间：回到单空间等值条件，不再带 IN。
	mock.ExpectQuery(`(?is)select p\.id,.*from projects AS p.*where p\.deleted_at IS NULL AND p\.space_id = \$1 AND \(\(p\.name ILIKE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "status", "updated_at"}))
	result, err = logicSvc.SearchProjects(&types.AgentProjectListRequest{
		Keyword: agentProjectListString("安全"), SpaceScope: agentProjectListString("current")})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if result.SpaceScope != "space" {
		t.Fatalf("space_scope=%q", result.SpaceScope)
	}
}

// 模型顺手把页面空间 ID 填进 space_id 时，跨空间类查询不能被它收窄（test 实测撞上过，答成"0 条"）。
// 明说 space_scope=current、点名别的空间、不带跨空间类筛选、或没有页面空间的调用方，都照原样执行。
func TestSearchProjectsIgnoresPageSpaceIDOnCrossSpaceQueries(t *testing.T) {
	risk := []string{"at_risk", "off_track"}
	cases := []struct {
		name      string
		pageSpace string
		request   *types.AgentProjectListRequest
		wantSpace string
		wantScope string
		wantNote  bool
	}{
		{"page space id on a health query is ignored", "space-here",
			&types.AgentProjectListRequest{HealthStatuses: risk, SpaceID: agentProjectListString("space-here")}, "", "all", true},
		{"page space id on a keyword query is ignored", "space-here",
			&types.AgentProjectListRequest{Keyword: agentProjectListString("风险"), SpaceID: agentProjectListString("space-here")}, "", "all", true},
		{"page space id on a created-date query is ignored", "space-here",
			&types.AgentProjectListRequest{CreatedFrom: agentProjectListString("2026-11-17"), SpaceID: agentProjectListString("space-here")}, "", "all", true},
		{"explicit current keeps the page space", "space-here",
			&types.AgentProjectListRequest{HealthStatuses: risk, SpaceID: agentProjectListString("space-here"), SpaceScope: agentProjectListString("current")}, "space-here", "space", false},
		{"another space is honoured", "space-here",
			&types.AgentProjectListRequest{HealthStatuses: risk, SpaceID: agentProjectListString("space-there")}, "space-there", "space", false},
		{"page space id without cross-space filters is honoured", "space-here",
			&types.AgentProjectListRequest{Statuses: []string{"in_progress"}, SpaceID: agentProjectListString("space-here")}, "space-here", "space", false},
		{"callers without a page space are never rewritten", "",
			&types.AgentProjectListRequest{HealthStatuses: risk, SpaceID: agentProjectListString("space-here")}, "space-here", "space", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logicSvc, projectRepo := agentProjectScopeTestLogic(tc.pageSpace, nil, agentProjectScopeRows())
			result, err := logicSvc.SearchProjects(tc.request)
			if err != nil {
				t.Fatal(err)
			}
			if projectRepo.lastFilter.SpaceID != tc.wantSpace || result.SpaceScope != tc.wantScope {
				t.Fatalf("queried space=%q scope=%q, want %q/%q", projectRepo.lastFilter.SpaceID, result.SpaceScope, tc.wantSpace, tc.wantScope)
			}
			if (result.ScopeNote != "") != tc.wantNote {
				t.Fatalf("scope_note=%q, wantNote=%v", result.ScopeNote, tc.wantNote)
			}
			if tc.wantNote && !strings.Contains(result.ScopeNote, `space_scope="current"`) {
				t.Fatalf("scope_note must tell the model how to narrow: %q", result.ScopeNote)
			}
		})
	}
}

// 越权管道空间必须经 pipedSpaceIDForRead 丢弃：既不能进入查询过滤条件，也不能绕过空间授权。
func TestSearchProjectsUnauthorizedPipedSpaceDoesNotFilterOrBypassAuth(t *testing.T) {
	authPerm := map[string]interface{}{
		"authorized_space_ids": []string{"space-here"},
	}

	t.Run("default query drops unauthorized pipe and stays within authorized spaces", func(t *testing.T) {
		logicSvc, projectRepo := agentProjectScopeTestLogic("space-hidden", authPerm, agentProjectScopeRows())
		result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if projectRepo.lastFilter.SpaceID != "" {
			t.Fatalf("unauthorized pipe must not become filter space_id: got %q", projectRepo.lastFilter.SpaceID)
		}
		if result.SpaceScope != "all" || result.ScopeNote != "" {
			t.Fatalf("space_scope=%q scope_note=%q, want all/empty", result.SpaceScope, result.ScopeNote)
		}
		ids := make([]string, 0, len(result.Projects))
		for _, p := range result.Projects {
			if p.Space != nil && p.Space.ID == "space-hidden" {
				t.Fatalf("unauthorized space project leaked: %+v", p)
			}
			ids = append(ids, p.ID)
		}
		sort.Strings(ids)
		if got := strings.Join(ids, ","); got != "here-fine,here-risk" {
			t.Fatalf("visible projects=%q, want here-fine,here-risk", got)
		}
	})

	t.Run("explicit current rejects unauthorized pipe without querying repository", func(t *testing.T) {
		logicSvc, projectRepo := agentProjectScopeTestLogic("space-hidden", authPerm, agentProjectScopeRows())
		_, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
			SpaceScope: agentProjectListString("current"),
		})
		if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "space_id") {
			t.Fatalf("err=%v, want ErrAgentValidation pointing at space_id", err)
		}
		if projectRepo.lastFilter.CurrentUserID != "" {
			t.Fatal("repository must not be queried when piped page space is unauthorized")
		}
	})

	t.Run("cross-space query ignores unauthorized pipe and enforces authorized_space_ids", func(t *testing.T) {
		logicSvc, projectRepo := agentProjectScopeTestLogic("space-hidden", authPerm, agentProjectScopeRows())
		result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
			HealthStatuses: []string{"at_risk", "off_track"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if projectRepo.lastFilter.SpaceID != "" || result.SpaceScope != "all" || result.ScopeNote != "" {
			t.Fatalf("filter=%q scope=%q note=%q", projectRepo.lastFilter.SpaceID, result.SpaceScope, result.ScopeNote)
		}
		if result.Total != 1 || result.Projects[0].ID != "here-risk" {
			t.Fatalf("projects=%+v, want only here-risk", result.Projects)
		}
	})

	t.Run("explicit space_id matching unauthorized pipe is not rewritten as page space", func(t *testing.T) {
		logicSvc, projectRepo := agentProjectScopeTestLogic("space-hidden", authPerm, agentProjectScopeRows())
		result, err := logicSvc.SearchProjects(&types.AgentProjectListRequest{
			HealthStatuses: []string{"at_risk"},
			SpaceID:        agentProjectListString("space-hidden"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.ScopeNote != "" {
			t.Fatalf("unauthorized pipe must not trigger page-space rewrite note: %q", result.ScopeNote)
		}
		if projectRepo.lastFilter.SpaceID != "space-hidden" || result.SpaceScope != "space" {
			t.Fatalf("filter=%q scope=%q, want explicit space_id preserved without pipe rewrite", projectRepo.lastFilter.SpaceID, result.SpaceScope)
		}
	})
}
