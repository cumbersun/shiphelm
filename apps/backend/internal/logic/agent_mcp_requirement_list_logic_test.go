package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type requirementListRequirementsModel struct {
	model.RequirementsModel
	rows       []*model.Requirements
	byID       map[string]*model.Requirements
	lastFilter model.RequirementsFilter
	lastLimit  int
}

func (m *requirementListRequirementsModel) Count(_ context.Context, filter model.RequirementsFilter) (int64, error) {
	m.lastFilter = filter
	return int64(len(m.rows)), nil
}

func (m *requirementListRequirementsModel) FindList(_ context.Context, filter model.RequirementsFilter, _, limit int) ([]*model.Requirements, error) {
	m.lastFilter = filter
	m.lastLimit = limit
	return m.rows, nil
}

func (m *requirementListRequirementsModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if row := m.byID[id]; row != nil {
		return row, nil
	}
	return nil, model.ErrNotFound
}

type requirementListParticipantsModel struct {
	model.RequirementParticipantsModel
	rows               []*model.RequirementParticipants
	calls              int
	lastRequirementIDs []string
}

func (m *requirementListParticipantsModel) FindByRequirements(_ context.Context, requirementIDs []string) ([]*model.RequirementParticipants, error) {
	m.calls++
	m.lastRequirementIDs = append([]string(nil), requirementIDs...)
	return m.rows, nil
}

type requirementListUsersModel struct {
	model.UsersModel
	rowsByID map[string]*model.Users
	calls    int
	lastIDs  []string
}

func (m *requirementListUsersModel) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	m.calls++
	m.lastIDs = append([]string(nil), ids...)
	rows := make([]*model.Users, 0, len(ids))
	for _, id := range ids {
		if row := m.rowsByID[id]; row != nil {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type requirementListProjectsModel struct {
	model.ProjectsModel
	rowsByID map[string]*model.Projects
	calls    map[string]int
}

type requirementListPhasesModel struct {
	model.RequirementPhasesModel
	rows               []*model.RequirementPhases
	calls              int
	lastRequirementIDs []string
}

func (m *requirementListPhasesModel) FindByRequirements(_ context.Context, requirementIDs []string) ([]*model.RequirementPhases, error) {
	m.calls++
	m.lastRequirementIDs = append([]string(nil), requirementIDs...)
	return m.rows, nil
}

func (m *requirementListProjectsModel) FindOne(_ context.Context, id string) (*model.Projects, error) {
	if m.calls == nil {
		m.calls = map[string]int{}
	}
	m.calls[id]++
	if row := m.rowsByID[id]; row != nil {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func agentRequirementListString(value string) *string {
	return &value
}

func agentRequirementListInt(value int) *int {
	return &value
}

func TestNormalizeAgentRequirementListRequest(t *testing.T) {
	t.Parallel()
	const userID = "11111111-1111-4111-8111-111111111111"

	t.Run("normalizes optional text and de-duplicates arrays", func(t *testing.T) {
		t.Parallel()

		got, err := normalizeAgentRequirementListRequest(&types.AgentRequirementListRequest{
			UserID:              agentRequirementListString(" " + userID + " "),
			SpaceID:             agentRequirementListString(" space-1 "),
			AvailableForProject: agentRequirementListString(" project-target "),
			Limit:               agentRequirementListInt(10),
			Statuses:            []string{"completed", "completed", "in_progress"},
			Priorities:          []string{"P1", "P0", "P1"},
			Title:               agentRequirementListString(" Codr "),
			ProjectID:           agentRequirementListString(" project-1 "),
			ProjectName:         agentRequirementListString(" 工作台 "),
			ExpectedGoLiveFrom:  agentRequirementListString(" 2026-07-01 "),
			ExpectedGoLiveTo:    agentRequirementListString(" 2026-07-31 "),
			UpdatedAtFrom:       agentRequirementListString(" 2026-06-01 "),
			UpdatedAtTo:         agentRequirementListString(" 2026-06-30 "),
		})
		if err != nil {
			t.Fatalf("normalize request: %v", err)
		}
		if got.UserID != userID || got.SpaceID != "space-1" || got.AvailableForProject != "project-target" || got.Limit != 10 || got.Title != "Codr" || got.ProjectID != "project-1" || got.ProjectName != "工作台" {
			t.Fatalf("normalized text = %+v", got)
		}
		if got.ExpectedGoLiveFrom == nil || got.ExpectedGoLiveTo == nil || got.ExpectedGoLiveFrom.Format(types.TimeFormatDate) != "2026-07-01" || got.ExpectedGoLiveTo.Format(types.TimeFormatDate) != "2026-07-31" {
			t.Fatalf("normalized dates = %+v", got)
		}
		if got.UpdatedAtFrom == nil || got.UpdatedAtTo == nil || got.UpdatedAtFrom.Format(types.TimeFormatDate) != "2026-06-01" || got.UpdatedAtTo.Format(types.TimeFormatDate) != "2026-06-30" {
			t.Fatalf("normalized updated dates = %+v", got)
		}
		if !reflect.DeepEqual(got.Statuses, []string{"completed", "in_progress"}) {
			t.Fatalf("statuses = %v", got.Statuses)
		}
		if !reflect.DeepEqual(got.Priorities, []string{"P1", "P0"}) {
			t.Fatalf("priorities = %v", got.Priorities)
		}
	})

	t.Run("allows omitted filters", func(t *testing.T) {
		t.Parallel()

		for _, request := range []*types.AgentRequirementListRequest{nil, {}} {
			got, err := normalizeAgentRequirementListRequest(request)
			if err != nil {
				t.Fatalf("normalize request: %v", err)
			}
			// 默认 limit 从 20 改成 10（REQ-3732 8.4）：以前后端写 20、describe 写 10、
			// agent-mcp 再硬塞一个 10，三处不同源。现在只由 agentRequirementListDefaultLimit 定义一处，
			// 这里直接引用常量，避免又把数字抄成第四份。
			if got.UserID != "" || got.Title != "" || got.ProjectID != "" || got.ProjectName != "" || got.Statuses != nil || got.Priorities != nil || got.Limit != agentRequirementListDefaultLimit {
				t.Fatalf("normalized request = %+v", got)
			}
		}
	})

	t.Run("rejects invalid filters", func(t *testing.T) {
		t.Parallel()

		invalid := []*types.AgentRequirementListRequest{
			{Statuses: []string{}},
			{Statuses: []string{"blocked"}},
			{Statuses: []string{"completed", "in_progress", "terminated", "completed"}},
			{Priorities: []string{}},
			{Priorities: []string{"P9"}},
			{Priorities: []string{"P0", "P1", "P2", "P3", "P0"}},
			{UserID: agentRequirementListString("")},
			{UserID: agentRequirementListString("测试-PM")},
			{SpaceID: agentRequirementListString("   ")},
			{AvailableForProject: agentRequirementListString("   ")},
			{Limit: agentRequirementListInt(0)},
			{Limit: agentRequirementListInt(101)},
			{ProjectID: agentRequirementListString("   ")},
			{Title: agentRequirementListString("")},
			{ProjectName: agentRequirementListString("   ")},
			{UserID: agentRequirementListString(strings.Repeat("u", 129))},
			{SpaceID: agentRequirementListString(strings.Repeat("s", 129))},
			{ProjectID: agentRequirementListString(strings.Repeat("p", 129))},
			{Title: agentRequirementListString(strings.Repeat("题", 201))},
			{ProjectName: agentRequirementListString(strings.Repeat("项", 201))},
			{ExpectedGoLiveFrom: agentRequirementListString("")},
			{ExpectedGoLiveFrom: agentRequirementListString("2026-02-31")},
			{ExpectedGoLiveFrom: agentRequirementListString("2026-08-01"), ExpectedGoLiveTo: agentRequirementListString("2026-07-31")},
			{UpdatedAtFrom: agentRequirementListString("")},
			{UpdatedAtFrom: agentRequirementListString("2026-02-31")},
			{UpdatedAtFrom: agentRequirementListString("2026-08-01"), UpdatedAtTo: agentRequirementListString("2026-07-31")},
		}
		for _, request := range invalid {
			if _, err := normalizeAgentRequirementListRequest(request); !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("request=%+v err=%v", request, err)
			}
		}
	})
}

func TestSearchRequirementsAppliesAvailableProjectAndLimitAfterSorting(t *testing.T) {
	baseTime := time.Date(2026, 7, 24, 1, 0, 0, 0, time.UTC)
	rows := []*model.Requirements{
		{Id: "req-old", RequirementNo: "REQ-OLD", Title: "Old", Status: "OPEN", Priority: "P1", ProjectId: sql.NullString{String: "project-old", Valid: true}, UpdatedAt: baseTime},
		{Id: "req-new", RequirementNo: "REQ-NEW", Title: "New", Summary: sql.NullString{String: "日报进展摘要", Valid: true}, Status: "OPEN", Priority: "P0", ProjectId: sql.NullString{String: "project-new", Valid: true}, UpdatedAt: baseTime.Add(time.Hour)},
	}
	requirementsModel := &requirementListRequirementsModel{
		rows: rows,
		byID: map[string]*model.Requirements{"req-old": rows[0], "req-new": rows[1]},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirementsModel,
		RequirementParticipantsModel: &requirementListParticipantsModel{},
		UsersModel:                   &requirementListUsersModel{rowsByID: map[string]*model.Users{}},
		ProjectsModel: &requirementListProjectsModel{rowsByID: map[string]*model.Projects{
			"project-old": {Id: "project-old", Name: "Old project"},
			"project-new": {Id: "project-new", Name: "New project"},
		}},
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		AvailableForProject: agentRequirementListString(" project-target "),
		Limit:               agentRequirementListInt(1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if requirementsModel.lastFilter.AvailableForProject != "project-target" {
		t.Fatalf("filter=%+v", requirementsModel.lastFilter)
	}
	if result.Total != 2 || len(result.Requirements) != 1 || result.Requirements[0].ID != "req-new" || result.Requirements[0].Summary != "日报进展摘要" {
		t.Fatalf("result=%+v", result)
	}
}

func TestSearchRequirementsPassesSpaceAndProjectScopeToRepository(t *testing.T) {
	rows := []*model.Requirements{{
		Id:        "req-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
		Title:     "Scoped requirement",
		Status:    "OPEN",
		Priority:  "P1",
	}}
	requirementsModel := &requirementListRequirementsModel{
		rows: rows,
		byID: map[string]*model.Requirements{"req-1": rows[0]},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirementsModel,
		RequirementParticipantsModel: &requirementListParticipantsModel{},
		UsersModel:                   &requirementListUsersModel{rowsByID: map[string]*model.Users{}},
		ProjectsModel: &requirementListProjectsModel{rowsByID: map[string]*model.Projects{
			"project-1": {Id: "project-1", Name: "Project One"},
		}},
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		SpaceID:   agentRequirementListString(" space-1 "),
		ProjectID: agentRequirementListString(" project-1 "),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 {
		t.Fatalf("result=%+v", result)
	}
	if requirementsModel.lastFilter.SpaceID != "space-1" || requirementsModel.lastFilter.ProjectID != "project-1" {
		t.Fatalf("filter=%+v", requirementsModel.lastFilter)
	}
}

func TestSearchRequirementsUsesPageListVisibilityScope(t *testing.T) {
	viewerID := "viewer-1"
	row := &model.Requirements{
		Id:        "req-created",
		Title:     "Created by current user",
		Status:    "OPEN",
		Priority:  "P1",
		CreatedBy: sql.NullString{String: viewerID, Valid: true},
	}
	requirementsModel := &requirementListRequirementsModel{
		rows: []*model.Requirements{row},
		byID: map[string]*model.Requirements{row.Id: row},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, viewerID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"business-1"},
		"authorized_space_ids":    []string{"space-1"},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirementsModel,
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		SpaceID:  agentRequirementListString("space-1"),
		Statuses: []string{"in_progress"},
	})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	if result.Total != 1 {
		t.Fatalf("result=%+v", result)
	}
	if !reflect.DeepEqual(requirementsModel.lastFilter.BusinessIDs, []string{"business-1"}) {
		t.Fatalf("business scope=%v", requirementsModel.lastFilter.BusinessIDs)
	}
	if requirementsModel.lastFilter.CurrentUserID != viewerID {
		t.Fatalf("current user scope=%q", requirementsModel.lastFilter.CurrentUserID)
	}
	if requirementsModel.lastFilter.SpaceID != "space-1" {
		t.Fatalf("space scope=%q", requirementsModel.lastFilter.SpaceID)
	}
}

func TestSearchRequirementsMatchesPageWhenPermissionMiddlewareDisabled(t *testing.T) {
	viewerID := "viewer-1"
	rows := []*model.Requirements{
		{Id: "req-related", Title: "Related", Status: "OPEN", Priority: "P1", CreatedBy: sql.NullString{String: viewerID, Valid: true}},
		{Id: "req-space-visible", Title: "Space visible", Status: "OPEN", Priority: "P1", CreatedBy: sql.NullString{String: "another-user", Valid: true}},
	}
	requirementsModel := &requirementListRequirementsModel{
		rows: rows,
		byID: map[string]*model.Requirements{
			rows[0].Id: rows[0],
			rows[1].Id: rows[1],
		},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, viewerID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}},
		ModelStores: svc.ModelStores{
			RequirementsModel: requirementsModel,
		},
	})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		SpaceID:  agentRequirementListString("space-1"),
		Statuses: []string{"in_progress"},
	})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	if result.Total != 2 || len(result.Requirements) != 2 {
		t.Fatalf("result=%+v", result)
	}
	got := map[string]bool{}
	for _, item := range result.Requirements {
		got[item.ID] = true
	}
	if !got["req-related"] || !got["req-space-visible"] {
		t.Fatalf("requirements=%v", got)
	}
}

func TestSearchRequirementsFailsClosedWhenPermissionScopeIsMissing(t *testing.T) {
	viewerID := "viewer-1"
	rows := []*model.Requirements{
		{Id: "req-related", Title: "Related", Status: "OPEN", Priority: "P1", CreatedBy: sql.NullString{String: viewerID, Valid: true}},
		{Id: "req-hidden", Title: "Hidden", Status: "OPEN", Priority: "P1", CreatedBy: sql.NullString{String: "another-user", Valid: true}},
	}
	requirementsModel := &requirementListRequirementsModel{
		rows: rows,
		byID: map[string]*model.Requirements{
			rows[0].Id: rows[0],
			rows[1].Id: rows[1],
		},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, viewerID)
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirementsModel,
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		SpaceID: agentRequirementListString("space-1"),
	})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	if result.Total != 1 || len(result.Requirements) != 1 || result.Requirements[0].ID != "req-related" {
		t.Fatalf("result=%+v", result)
	}
}

// 默认页大小 2026-09-15 由 20 收成 10（REQ-3732 8.4，与 describe 同源），
// 测试名与断言一并改掉——名字里留着 "Twenty" 会让下一个人以为默认还是 20。
func TestSearchRequirementsDefaultsToLatestPageOfVisibleCombinedMatches(t *testing.T) {
	viewerID := "viewer-1"
	filterUserID := "22222222-2222-4222-8222-222222222222"
	projectID := "project-workbench"
	ownerID := "owner-1"
	baseTime := time.Date(2026, 7, 15, 2, 0, 0, 0, time.UTC)
	expectedGoLive := time.Date(2026, 7, 30, 0, 0, 0, 0, time.UTC)

	rows := make([]*model.Requirements, 0, 102)
	participants := make([]*model.RequirementParticipants, 0, 102)
	byID := make(map[string]*model.Requirements, 102)
	for i := 0; i < 101; i++ {
		status := "OPEN"
		if i%2 == 1 {
			status = "DONE"
		}
		row := &model.Requirements{
			Id:                fmt.Sprintf("req-%03d", i),
			RequirementNo:     fmt.Sprintf("WB-%03d", i),
			ProjectId:         sql.NullString{String: projectID, Valid: true},
			PmUserId:          sql.NullString{String: ownerID, Valid: true},
			Title:             fmt.Sprintf("Gate CoDr 工作台需求 %03d", i),
			Description:       "must never be exposed",
			Priority:          []string{"P0", "P1"}[i%2],
			Status:            status,
			CurrentPhaseCode:  "DEVELOPMENT",
			ExpectedReleaseAt: sql.NullTime{Time: expectedGoLive, Valid: true},
			UpdatedAt:         baseTime.Add(time.Duration(i) * time.Second),
			CreatedBy:         sql.NullString{String: viewerID, Valid: true},
			Extra:             `{"private":"must never be exposed"}`,
		}
		rows = append(rows, row)
		byID[row.Id] = row
		participants = append(participants, &model.RequirementParticipants{RequirementId: row.Id, UserId: filterUserID})
	}
	hidden := &model.Requirements{
		Id:            "req-hidden",
		RequirementNo: "WB-HIDDEN",
		ProjectId:     sql.NullString{String: projectID, Valid: true},
		PmUserId:      sql.NullString{String: ownerID, Valid: true},
		Title:         "Gate CODR hidden title",
		Priority:      "P0",
		Status:        "OPEN",
		UpdatedAt:     baseTime.Add(10 * time.Minute),
		CreatedBy:     sql.NullString{String: "other-viewer", Valid: true},
	}
	rows = append(rows, hidden)
	byID[hidden.Id] = hidden
	participants = append(participants, &model.RequirementParticipants{RequirementId: hidden.Id, UserId: filterUserID})

	requirementsModel := &requirementListRequirementsModel{rows: rows, byID: byID}
	participantsModel := &requirementListParticipantsModel{rows: participants}
	usersModel := &requirementListUsersModel{rowsByID: map[string]*model.Users{
		ownerID:      {Id: ownerID, Username: "张三"},
		filterUserID: {Id: filterUserID, Username: "筛选用户"},
	}}
	projectsModel := &requirementListProjectsModel{rowsByID: map[string]*model.Projects{
		projectID: {Id: projectID, Name: "GateCodrive 工作台"},
	}}
	phasesModel := &requirementListPhasesModel{rows: []*model.RequirementPhases{
		{RequirementId: "req-100", PhaseCode: "DEVELOPMENT", PhaseName: "研发阶段"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, viewerID)
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirementsModel,
		RequirementParticipantsModel: participantsModel,
		RequirementPhasesModel:       phasesModel,
		UsersModel:                   usersModel,
		ProjectsModel:                projectsModel,
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		UserID:             agentRequirementListString(filterUserID),
		Statuses:           []string{"in_progress", "completed"},
		Priorities:         []string{"P0", "P1"},
		Title:              agentRequirementListString("CODR"),
		ProjectName:        agentRequirementListString("工作台"),
		ExpectedGoLiveFrom: agentRequirementListString("2026-07-01"),
		ExpectedGoLiveTo:   agentRequirementListString("2026-07-30"),
	})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	if result.Total != 101 || len(result.Requirements) != agentRequirementListDefaultLimit || !result.Truncated {
		t.Fatalf("total=%d len=%d", result.Total, len(result.Requirements))
	}
	if requirementsModel.lastLimit != 102 {
		t.Fatalf("backend list limit=%d", requirementsModel.lastLimit)
	}
	last := len(result.Requirements) - 1
	if result.Requirements[0].ID != "req-100" || result.Requirements[last].ID != "req-091" {
		t.Fatalf("unexpected sort: first=%s last=%s", result.Requirements[0].ID, result.Requirements[last].ID)
	}
	// 还有下一页时必须给出游标，否则调用方拿不到第二页（REQ-3732 8.2）。
	if result.NextCursor == "" {
		t.Fatalf("truncated 了却没给 next_cursor")
	}
	if result.Requirements[0].Owner == nil || result.Requirements[0].Owner.ID != ownerID || result.Requirements[0].Owner.Name != "张三" {
		t.Fatalf("owner=%+v", result.Requirements[0].Owner)
	}
	if result.Requirements[0].ExpectedGoLive == nil || *result.Requirements[0].ExpectedGoLive != "2026-07-30" {
		t.Fatalf("expected_go_live=%v", result.Requirements[0].ExpectedGoLive)
	}
	if result.Requirements[0].StatusLabel != "进行中" || result.Requirements[0].CurrentPhaseName != "研发阶段" {
		t.Fatalf("display fields=%+v", result.Requirements[0])
	}
	if projectsModel.calls[projectID] != 1 || participantsModel.calls != 1 || phasesModel.calls != 1 || usersModel.calls != 1 {
		t.Fatalf("batch calls: project=%d participants=%d phases=%d users=%d", projectsModel.calls[projectID], participantsModel.calls, phasesModel.calls, usersModel.calls)
	}
	for _, id := range participantsModel.lastRequirementIDs {
		if id == hidden.Id {
			t.Fatal("hidden requirement was included in batch loading")
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	for _, forbidden := range []string{`"project"`, `"description"`, `"extra"`, `"members"`, `"nodes"`, `"work_items"`, "hidden title"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("response contains forbidden value %q: %s", forbidden, encoded)
		}
	}
}

func TestSearchRequirementsFiltersExpectedGoLiveInclusive(t *testing.T) {
	rows := []*model.Requirements{
		{Id: "before", Title: "Before", Status: "OPEN", Priority: "P1", ExpectedReleaseAt: sql.NullTime{Time: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC), Valid: true}},
		{Id: "lower", Title: "Lower", Status: "OPEN", Priority: "P1", ExpectedReleaseAt: sql.NullTime{Time: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), Valid: true}},
		{Id: "upper", Title: "Upper", Status: "OPEN", Priority: "P1", ExpectedReleaseAt: sql.NullTime{Time: time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC), Valid: true}},
		{Id: "missing", Title: "Missing", Status: "OPEN", Priority: "P1"},
	}
	byID := make(map[string]*model.Requirements, len(rows))
	for _, row := range rows {
		byID[row.Id] = row
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            &requirementListRequirementsModel{rows: rows, byID: byID},
		RequirementParticipantsModel: &requirementListParticipantsModel{},
		UsersModel:                   &requirementListUsersModel{rowsByID: map[string]*model.Users{}},
		ProjectsModel:                &requirementListProjectsModel{rowsByID: map[string]*model.Projects{}},
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{
		ExpectedGoLiveFrom: agentRequirementListString("2026-07-01"),
		ExpectedGoLiveTo:   agentRequirementListString("2026-07-31"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 2 || len(result.Requirements) != 2 {
		t.Fatalf("result=%+v", result)
	}
	got := map[string]bool{}
	for _, item := range result.Requirements {
		got[item.ID] = true
		if item.ExpectedGoLive == nil {
			t.Fatalf("missing expected_go_live: %+v", item)
		}
	}
	if !got["lower"] || !got["upper"] || got["before"] || got["missing"] {
		t.Fatalf("matched=%v", got)
	}
}

func TestSearchRequirementsMatchesEverySupportedUserRelation(t *testing.T) {
	targetUserID := "33333333-3333-4333-8333-333333333333"
	rows := []*model.Requirements{
		{Id: "created", Title: "created", Status: "OPEN", Priority: "P1", CreatedBy: sql.NullString{String: targetUserID, Valid: true}},
		{Id: "owner", Title: "owner", Status: "OPEN", Priority: "P1", PmUserId: sql.NullString{String: targetUserID, Valid: true}},
		{Id: "proposer", Title: "proposer", Status: "OPEN", Priority: "P1", ProposerUserId: sql.NullString{String: targetUserID, Valid: true}},
		{Id: "extra-creator", Title: "extra creator", Status: "OPEN", Priority: "P1", Extra: fmt.Sprintf(`{"lifecycle":{"creatorId":%q}}`, targetUserID)},
		{Id: "extra-member", Title: "extra member", Status: "OPEN", Priority: "P1", Extra: fmt.Sprintf(`{"lifecycle":{"members":[{"roleKey":"RD","memberType":"MEMBER","users":[%q]}]}}`, targetUserID)},
		{Id: "participant", Title: "participant", Status: "OPEN", Priority: "P1"},
		{Id: "unrelated", Title: "unrelated", Status: "OPEN", Priority: "P1"},
	}
	byID := make(map[string]*model.Requirements, len(rows))
	for _, row := range rows {
		byID[row.Id] = row
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: &requirementListRequirementsModel{rows: rows, byID: byID},
		RequirementParticipantsModel: &requirementListParticipantsModel{rows: []*model.RequirementParticipants{
			{RequirementId: "participant", UserId: targetUserID},
		}},
		UsersModel: &requirementListUsersModel{rowsByID: map[string]*model.Users{
			targetUserID: {Id: targetUserID, Username: "目标用户"},
		}},
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{UserID: agentRequirementListString(targetUserID)})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	got := make(map[string]bool, len(result.Requirements))
	for _, item := range result.Requirements {
		got[item.ID] = true
	}
	for _, id := range []string{"created", "owner", "proposer", "extra-creator", "extra-member", "participant"} {
		if !got[id] {
			t.Errorf("relation %q did not match", id)
		}
	}
	if got["unrelated"] || result.Total != 6 {
		t.Fatalf("matched=%v total=%d", got, result.Total)
	}

	missing, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{UserID: agentRequirementListString("44444444-4444-4444-8444-444444444444")})
	if err != nil {
		t.Fatalf("search missing user: %v", err)
	}
	if missing.Total != 0 || missing.Requirements == nil || len(missing.Requirements) != 0 {
		t.Fatalf("missing user result=%+v", missing)
	}
}

func TestSearchRequirementsProjectsNullOwnerAndStableSort(t *testing.T) {
	timestamp := time.Date(2026, 7, 15, 3, 0, 0, 0, time.UTC)
	rows := []*model.Requirements{
		{Id: "req-b", RequirementNo: "WB-B", Title: "B", Status: "TERMINATED", Priority: "P3", ProjectId: sql.NullString{String: "missing-project", Valid: true}, PmUserId: sql.NullString{String: "missing-owner", Valid: true}, UpdatedAt: timestamp},
		{Id: "req-a", RequirementNo: "WB-A", Title: "A", Status: "DONE", Priority: "P2", UpdatedAt: timestamp},
	}
	byID := map[string]*model.Requirements{"req-a": rows[1], "req-b": rows[0]}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            &requirementListRequirementsModel{rows: rows, byID: byID},
		RequirementParticipantsModel: &requirementListParticipantsModel{},
		UsersModel:                   &requirementListUsersModel{rowsByID: map[string]*model.Users{}},
		ProjectsModel:                &requirementListProjectsModel{rowsByID: map[string]*model.Projects{}},
	}})

	result, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	if len(result.Requirements) != 2 || result.Requirements[0].ID != "req-a" || result.Requirements[1].ID != "req-b" {
		t.Fatalf("stable sort=%+v", result.Requirements)
	}
	if result.Requirements[0].Status != "completed" || result.Requirements[1].Status != "terminated" {
		t.Fatalf("statuses=%q,%q", result.Requirements[0].Status, result.Requirements[1].Status)
	}
	if result.Requirements[1].Owner != nil {
		t.Fatalf("missing associations were exposed: %+v", result.Requirements[1])
	}

	missingProject, err := logicSvc.SearchRequirements(&types.AgentRequirementListRequest{ProjectID: agentRequirementListString("missing-project")})
	if err != nil {
		t.Fatalf("search missing project: %v", err)
	}
	if missingProject.Total != 0 || missingProject.Requirements == nil || len(missingProject.Requirements) != 0 {
		t.Fatalf("missing project result=%+v", missingProject)
	}
}

func TestSearchRequirementsKeepsCurrentUserRowsForInjectedEmptyBusinessScope(t *testing.T) {
	viewerID := "viewer-1"
	row := &model.Requirements{
		Id:        "req-created",
		Title:     "Created by current user",
		Status:    "OPEN",
		Priority:  "P1",
		CreatedBy: sql.NullString{String: viewerID, Valid: true},
	}
	requirementsModel := &requirementListRequirementsModel{
		rows: []*model.Requirements{row},
		byID: map[string]*model.Requirements{row.Id: row},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, viewerID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{},
		"authorized_space_ids":    []string{"space-1"},
	})
	result, err := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirementsModel,
	}}).SearchRequirements(&types.AgentRequirementListRequest{
		SpaceID: agentRequirementListString("space-1"),
	})
	if err != nil {
		t.Fatalf("search requirements: %v", err)
	}
	if result.Total != 1 || len(result.Requirements) != 1 || result.Requirements[0].ID != row.Id {
		t.Fatalf("result=%+v", result)
	}
	if requirementsModel.lastFilter.BusinessIDs == nil || len(requirementsModel.lastFilter.BusinessIDs) != 0 {
		t.Fatalf("empty business scope must stay active: %#v", requirementsModel.lastFilter.BusinessIDs)
	}
	if requirementsModel.lastFilter.CurrentUserID != viewerID {
		t.Fatalf("current user scope=%q", requirementsModel.lastFilter.CurrentUserID)
	}
}

// 日期按平台时区（UTC+8）解释：2026-07-01 的起点是 06-30T16:00Z，不是 07-01T00:00Z。
// 否则北京时间 7 月 1 日凌晨完成的需求会被 "Q3" 漏掉，与页面筛选口径不一致。
func TestAgentRequirementListDateParsedInPlatformTimezone(t *testing.T) {
	got, err := normalizeOptionalAgentRequirementListDate(agentRequirementListString("2026-07-01"), "completed_at_from")
	if err != nil || got == nil {
		t.Fatalf("parse: %v", err)
	}
	if want := "2026-06-30T16:00:00Z"; got.UTC().Format(time.RFC3339) != want {
		t.Fatalf("2026-07-01 起点 = %s, want %s", got.UTC().Format(time.RFC3339), want)
	}
	if got.Format(types.TimeFormatDate) != "2026-07-01" {
		t.Fatalf("按平台时区格式化应仍是 2026-07-01，得到 %s", got.Format(types.TimeFormatDate))
	}
}

func TestRequirementPageKeywordIncludesNumberWithoutChangingTitleFilter(t *testing.T) {
	rows := []*model.Requirements{{Id: "match", Title: "测试需求", RequirementNo: "REQ-1744", Status: "OPEN", Priority: "P3"}}
	byID := make(map[string]*model.Requirements, len(rows))
	for _, row := range rows {
		byID[row.Id] = row
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            &requirementListRequirementsModel{rows: rows, byID: byID},
		RequirementParticipantsModel: &requirementListParticipantsModel{},
		UsersModel:                   &requirementListUsersModel{rowsByID: map[string]*model.Users{}},
		ProjectsModel:                &requirementListProjectsModel{rowsByID: map[string]*model.Projects{}},
	}})

	for _, tc := range []struct {
		req   types.AgentRequirementListRequest
		total int
	}{
		{types.AgentRequirementListRequest{Keyword: agentRequirementListString("req-1744")}, 1},
		{types.AgentRequirementListRequest{Keyword: agentRequirementListString("需求 REQ-1")}, 1},
		{types.AgentRequirementListRequest{Title: agentRequirementListString("REQ-1744")}, 0},
		{types.AgentRequirementListRequest{Keyword: agentRequirementListString("REQ-2")}, 0},
	} {
		got, err := logicSvc.SearchRequirements(&tc.req)
		if err != nil || got.Total != tc.total {
			t.Fatalf("want %d, got %+v (%v)", tc.total, got, err)
		}
	}
}
