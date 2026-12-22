package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

type requirementContextNodesModel struct {
	model.RequirementNodesModel
	rows          []*model.RequirementNodes
	current       *model.RequirementNodes
	previousNodes []*model.RequirementNodes
	calls         int
	findOneCalls  int
	prevCalls     int
}

func (m *requirementContextNodesModel) FindByRequirement(context.Context, string) ([]*model.RequirementNodes, error) {
	m.calls++
	return m.rows, nil
}

func (m *requirementContextNodesModel) FindOne(context.Context, string) (*model.RequirementNodes, error) {
	m.findOneCalls++
	return m.current, nil
}

func (m *requirementContextNodesModel) FindByPhaseAndSortOrderLessThan(context.Context, string, int64) ([]*model.RequirementNodes, error) {
	m.prevCalls++
	return m.previousNodes, nil
}

type requirementContextPhasesModel struct {
	model.RequirementPhasesModel
	current   *model.RequirementPhases
	rows      []*model.RequirementPhases
	calls     int
	prevCalls int
}

func (m *requirementContextPhasesModel) FindByRequirement(context.Context, string) ([]*model.RequirementPhases, error) {
	m.calls++
	return m.rows, nil
}

func (m *requirementContextPhasesModel) FindOne(context.Context, string) (*model.RequirementPhases, error) {
	return m.current, nil
}

func (m *requirementContextPhasesModel) FindByRequirementAndOrderLessThan(context.Context, string, int64) ([]*model.RequirementPhases, error) {
	m.prevCalls++
	return []*model.RequirementPhases{}, nil
}

type requirementContextWorkItemsModel struct {
	model.WorkItemsModel
	rows       []*model.WorkItems
	calls      int
	lastFilter model.WorkItemsFilter
	lastLimit  int
}

func (m *requirementContextWorkItemsModel) FindList(_ context.Context, filter model.WorkItemsFilter, _, limit int) ([]*model.WorkItems, error) {
	m.calls++
	m.lastFilter = filter
	m.lastLimit = limit
	return m.rows, nil
}

type requirementContextAuditLogsModel struct {
	model.AuditLogsModel
	rows       []*model.AuditLogs
	calls      int
	lastFilter model.AuditLogsFilter
	lastLimit  int
}

type requirementContextParticipantsModel struct {
	model.RequirementParticipantsModel
	err   error
	calls int
}

func (m *requirementContextParticipantsModel) FindByRequirement(context.Context, string) ([]*model.RequirementParticipants, error) {
	m.calls++
	return nil, m.err
}

type requirementContextUsersModel struct {
	model.UsersModel
}

type requirementContextRolesModel struct {
	model.RolesModel
}

type agentResolveRequirementsModel struct {
	model.RequirementsModel
	rows       []*model.Requirements
	findByID   map[string]*model.Requirements
	spaceByID  map[string]string
	lastFilter model.RequirementsFilter
}

// 编号解析会打这个方法：嵌入的接口是 nil，不实现就会在解析时 panic，
// 而 panic 会让整个测试包提前中断——失败数"变少"其实是没跑完。
func (m *agentResolveRequirementsModel) FindOneByRequirementNo(_ context.Context, requirementNo string) (*model.Requirements, error) {
	for _, row := range m.rows {
		if row != nil && row.RequirementNo == requirementNo {
			return row, nil
		}
	}
	for _, row := range m.findByID {
		if row != nil && row.RequirementNo == requirementNo {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}

func (m *agentResolveRequirementsModel) Count(_ context.Context, filter model.RequirementsFilter) (int64, error) {
	m.lastFilter = filter
	return int64(len(m.filteredRows(filter))), nil
}

func (m *agentResolveRequirementsModel) FindList(_ context.Context, filter model.RequirementsFilter, _, limit int) ([]*model.Requirements, error) {
	m.lastFilter = filter
	rows := m.filteredRows(filter)
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

func (m *agentResolveRequirementsModel) filteredRows(filter model.RequirementsFilter) []*model.Requirements {
	rows := make([]*model.Requirements, 0, len(m.rows))
	for _, row := range m.rows {
		if row == nil || (filter.RequirementID != "" && row.Id != filter.RequirementID) {
			continue
		}
		if filter.ProjectID != "" && (!row.ProjectId.Valid || row.ProjectId.String != filter.ProjectID) {
			continue
		}
		if filter.SpaceID != "" && m.spaceByID[row.Id] != filter.SpaceID {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

func (m *agentResolveRequirementsModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if row := m.findByID[id]; row != nil {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func (m *agentResolveRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, id string) (string, error) {
	return m.spaceByID[id], nil
}

type agentResolveNodesModel struct {
	model.RequirementNodesModel
	rows               []*model.RequirementNodes
	findByID           map[string]*model.RequirementNodes
	lastRequirementIDs []string
}

func (m *agentResolveNodesModel) FindByRequirements(_ context.Context, requirementIDs []string) ([]*model.RequirementNodes, error) {
	m.lastRequirementIDs = append([]string(nil), requirementIDs...)
	return m.rows, nil
}

func (m *agentResolveNodesModel) FindOne(_ context.Context, id string) (*model.RequirementNodes, error) {
	if row := m.findByID[id]; row != nil {
		return row, nil
	}
	return nil, model.ErrNotFound
}

// T101（任务跳转报错）：fallback work_item 分支批量换 node_code 时用到。
func (m *agentResolveNodesModel) FindByIDs(_ context.Context, ids []string) ([]*model.RequirementNodes, error) {
	rows := make([]*model.RequirementNodes, 0, len(ids))
	for _, id := range ids {
		if row := m.findByID[id]; row != nil {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type agentSearchWorkItemsModel struct {
	model.WorkItemsModel
	rowsByRequirement map[string][]*model.WorkItems
	filters           []model.WorkItemsFilter
	countFilters      []model.WorkItemsFilter
}

func (m *agentSearchWorkItemsModel) filteredRows(filter model.WorkItemsFilter) []*model.WorkItems {
	requirementIDs := append([]string(nil), filter.RequirementIDs...)
	if filter.RequirementID != "" {
		requirementIDs = []string{filter.RequirementID}
	}
	result := make([]*model.WorkItems, 0)
	for _, requirementID := range requirementIDs {
		for _, row := range m.rowsByRequirement[requirementID] {
			if filter.RequirementNodeID != "" && row.RequirementNodeId != filter.RequirementNodeID {
				continue
			}
			if filter.AssigneeUserID != "" && nullableString(row.AssigneeUserId) != filter.AssigneeUserID {
				continue
			}
			if filter.Status != "" && row.Status != filter.Status {
				continue
			}
			if filter.Title != "" && !strings.Contains(strings.ToLower(row.Title), strings.ToLower(filter.Title)) {
				continue
			}
			result = append(result, row)
		}
	}
	return result
}

func (m *agentSearchWorkItemsModel) Count(_ context.Context, filter model.WorkItemsFilter) (int64, error) {
	m.countFilters = append(m.countFilters, filter)
	return int64(len(m.filteredRows(filter))), nil
}

func (m *agentSearchWorkItemsModel) FindList(_ context.Context, filter model.WorkItemsFilter, offset, limit int) ([]*model.WorkItems, error) {
	m.filters = append(m.filters, filter)
	rows := m.filteredRows(filter)
	if offset >= len(rows) {
		return []*model.WorkItems{}, nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end], nil
}

type agentSearchAuditLogsModel struct {
	model.AuditLogsModel
	rows        []*model.AuditLogs
	findFilters []model.AuditLogsFilter
	countFilter model.AuditLogsFilter
	countCalls  int
}

func (m *agentSearchAuditLogsModel) FindList(_ context.Context, filter model.AuditLogsFilter, offset, limit int) ([]*model.AuditLogs, error) {
	m.findFilters = append(m.findFilters, filter)
	rows := make([]*model.AuditLogs, 0, len(m.rows))
	for _, row := range m.rows {
		var contextData map[string]any
		_ = json.Unmarshal([]byte(row.Context), &contextData)
		if filter.ActionID != "" && contextData["actionId"] != filter.ActionID {
			continue
		}
		if filter.ResourceType != "" && row.ResourceType != filter.ResourceType {
			continue
		}
		if filter.ResourceID != "" && nullableString(row.ResourceId) != filter.ResourceID {
			continue
		}
		if filter.RequirementID != "" {
			contextRequirementID, _ := contextData["requirementId"].(string)
			isDirectRequirement := row.ResourceType == "REQUIREMENT" && nullableString(row.ResourceId) == filter.RequirementID
			if contextRequirementID != filter.RequirementID && !isDirectRequirement {
				continue
			}
		}
		if filter.ActionType != "" && row.ActionType != filter.ActionType {
			continue
		}
		if filter.ActorID != "" && nullableString(row.ActorId) != filter.ActorID {
			continue
		}
		rows = append(rows, row)
	}
	if offset >= len(rows) {
		return []*model.AuditLogs{}, nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end], nil
}

func (m *agentSearchAuditLogsModel) Count(_ context.Context, filter model.AuditLogsFilter) (int64, error) {
	m.countCalls++
	m.countFilter = filter
	rows, err := m.FindList(context.Background(), filter, 0, len(m.rows)+1)
	return int64(len(rows)), err
}

type agentSearchUsersModel struct {
	model.UsersModel
	rows      []*model.UserDirectoryRow
	lastCount model.DirectoryUsersParams
	lastFind  model.DirectoryUsersParams
}

type agentAuditUsersModel struct {
	model.UsersModel
	rows []*model.Users
}

func (m *agentAuditUsersModel) FindByIDs(_ context.Context, _ []string) ([]*model.Users, error) {
	return m.rows, nil
}

func (m *agentSearchUsersModel) CountDirectoryUsers(_ context.Context, params model.DirectoryUsersParams) (int64, error) {
	m.lastCount = params
	return int64(len(m.rows)), nil
}

func (m *agentSearchUsersModel) FindDirectoryUsers(_ context.Context, params model.DirectoryUsersParams) ([]*model.UserDirectoryRow, error) {
	m.lastFind = params
	rows := append([]*model.UserDirectoryRow(nil), m.rows...)
	if params.Limit <= 0 {
		return rows, nil
	}
	if params.Offset >= len(rows) {
		return []*model.UserDirectoryRow{}, nil
	}
	end := params.Offset + params.Limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[params.Offset:end], nil
}

func (m *requirementContextAuditLogsModel) FindList(_ context.Context, filter model.AuditLogsFilter, _, limit int) ([]*model.AuditLogs, error) {
	m.calls++
	m.lastFilter = filter
	m.lastLimit = limit
	return m.rows, nil
}

func TestResolveEntitiesReturnsAmbiguousVisibleNodes(t *testing.T) {
	requirement := &model.Requirements{Id: "req-1", Title: "可见需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows:     []*model.Requirements{requirement},
		findByID: map[string]*model.Requirements{"req-1": requirement},
	}
	nodes := &agentResolveNodesModel{rows: []*model.RequirementNodes{
		{Id: "node-1", RequirementId: "req-1", NodeCode: "develop", Title: "开发实现"},
		{Id: "node-2", RequirementId: "req-1", NodeCode: "develop-test", Title: "开发联调"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements, RequirementNodesModel: nodes,
	}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "开发", EntityTypes: []string{"node"}, RequirementID: "req-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "ambiguous" || result.Entity != nil || len(result.Candidates) != 2 {
		t.Fatalf("result=%+v", result)
	}
	if len(nodes.lastRequirementIDs) != 1 || nodes.lastRequirementIDs[0] != "req-1" {
		t.Fatalf("requirement scope=%v", nodes.lastRequirementIDs)
	}
}

func TestNormalizeAgentEntityResolveRejectsLimitThatCannotRepresentAmbiguity(t *testing.T) {
	_, _, _, err := normalizeAgentEntityResolveRequest(&types.AgentEntityResolveRequest{
		Query: "开发", EntityTypes: []string{"node"}, Limit: 1,
	})
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "between 2 and 20") {
		t.Fatalf("err=%v", err)
	}
}

func TestResolveEntitiesReturnsNotFoundWithoutLeakingInvisibleCandidate(t *testing.T) {
	visible := &model.Requirements{Id: "req-visible", Title: "普通需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	hidden := &model.Requirements{Id: "req-hidden", Title: "绝密迁移", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows: []*model.Requirements{visible, hidden},
		findByID: map[string]*model.Requirements{
			visible.Id: visible,
			hidden.Id:  hidden,
		},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "绝密", EntityTypes: []string{"requirement"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "not_found" || result.Entity != nil || len(result.Candidates) != 0 {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesSameNameVisibleAndInvisibleResolvesVisibleOnly(t *testing.T) {
	visible := &model.Requirements{Id: "req-visible", Title: "重复需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	hidden := &model.Requirements{Id: "req-hidden", Title: "重复需求", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows: []*model.Requirements{visible, hidden},
		findByID: map[string]*model.Requirements{
			visible.Id: visible,
			hidden.Id:  hidden,
		},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "重复需求", EntityTypes: []string{"requirement"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != visible.Id || len(result.Candidates) != 0 {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesRequirementResolvesByNumber(t *testing.T) {
	requirement := &model.Requirements{
		Id: "req-1", RequirementNo: "REQ-20260724-001", Title: "支付能力升级", Status: "in_progress",
		CreatedBy: sql.NullString{String: "user-1", Valid: true},
	}
	requirements := &agentResolveRequirementsModel{
		rows:     []*model.Requirements{requirement},
		findByID: map[string]*model.Requirements{requirement.Id: requirement},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}})

	byNumber, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: requirement.RequirementNo, EntityTypes: []string{"requirement"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if byNumber.Resolution != "resolved" || byNumber.Entity == nil || byNumber.Entity.ID != requirement.Id || len(byNumber.Candidates) != 0 {
		t.Fatalf("number result=%+v", byNumber)
	}
	byNormalizedNumber, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "  req-20260724-001  ", EntityTypes: []string{"requirement"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if byNormalizedNumber.Resolution != "resolved" || byNormalizedNumber.Entity == nil || byNormalizedNumber.Entity.ID != requirement.Id {
		t.Fatalf("normalized number result=%+v", byNormalizedNumber)
	}
	byStatus, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: requirement.Status, EntityTypes: []string{"requirement"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if byStatus.Resolution != "not_found" || byStatus.Entity != nil || len(byStatus.Candidates) != 0 {
		t.Fatalf("status result=%+v", byStatus)
	}

	for name, query := range map[string]string{"title": requirement.Title, "stable id": requirement.Id} {
		t.Run(name, func(t *testing.T) {
			result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
				Query: query, EntityTypes: []string{"requirement"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != requirement.Id {
				t.Fatalf("result=%+v", result)
			}
			if result.Entity.SecondaryText != requirement.RequirementNo {
				t.Fatalf("secondary_text=%q", result.Entity.SecondaryText)
			}
		})
	}
}

func TestResolveEntitiesDirectRequirementQueryResolvesByNumber(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)SELECT r\.\*, case when lower\(trim\(r\.id::text\)\) = lower\(trim\(\$1\)\) then 4.*when r\.requirement_no ILIKE \$2 ESCAPE '~' then 3.*FROM requirements AS r.*r\.title ILIKE .*lower\(trim\(r\.id::text\)\) = lower\(trim\(\$5\)\).*r\.requirement_no ILIKE \$6 ESCAPE '~'.*ORDER BY match_rank desc,lower\(r\.title\) asc,r\.id asc LIMIT \$7`).
		WithArgs("REQ-1", "%REQ-1%", "%REQ-1%", "%REQ-1%", "REQ-1", "%REQ-1%", 20).
		WillReturnRows(agentTestRequirementRows(time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC), "ACTIVE"))

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "REQ-1", EntityTypes: []string{"requirement"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "req-1" || result.Entity.SecondaryText != "REQ-1" {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResolveEntitiesExactNodeIDOutranksSubstring(t *testing.T) {
	requirement := &model.Requirements{Id: "req-1", Title: "可见需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	nodes := &agentResolveNodesModel{rows: []*model.RequirementNodes{
		{Id: "node-1", RequirementId: requirement.Id, NodeCode: "develop", Title: "开发"},
		{Id: "node-10", RequirementId: requirement.Id, NodeCode: "develop-more", Title: "开发扩展"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, RequirementNodesModel: nodes}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "node-1", EntityTypes: []string{"node"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "node-1" {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesSameExactNodeNameRemainsAmbiguous(t *testing.T) {
	requirement := &model.Requirements{Id: "req-1", Title: "可见需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	nodes := &agentResolveNodesModel{rows: []*model.RequirementNodes{
		{Id: "node-1", RequirementId: requirement.Id, NodeCode: "develop-a", Title: "开发"},
		{Id: "node-2", RequirementId: requirement.Id, NodeCode: "develop-b", Title: "开发"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, RequirementNodesModel: nodes}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "开发", EntityTypes: []string{"node"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "ambiguous" || result.Entity != nil || len(result.Candidates) != 2 {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesCapsHighestTierCandidatesAtTwenty(t *testing.T) {
	requirement := &model.Requirements{Id: "req-1", Title: "可见需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	nodeRows := make([]*model.RequirementNodes, 0, 25)
	for i := 0; i < 25; i++ {
		nodeRows = append(nodeRows, &model.RequirementNodes{Id: fmt.Sprintf("node-%02d", i), RequirementId: requirement.Id, NodeCode: fmt.Sprintf("develop-%02d", i), Title: "开发"})
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, RequirementNodesModel: &agentResolveNodesModel{rows: nodeRows}}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "开发", EntityTypes: []string{"node"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "ambiguous" || len(result.Candidates) != 20 {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesDirectNodeQueryWithoutRequirementPreload(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)SELECT rn\.id, rn\.requirement_id, r\.title AS requirement_title, rn\.node_code, rn\.title,\s*case when lower\(trim\(rn\.id::text\)\) = lower\(trim\(\$1\)\) then 3.*FROM requirement_nodes AS rn.*JOIN requirements r ON r\.id = rn\.requirement_id.*rn\.id::text ILIKE .*rn\.node_code ILIKE .*rn\.title ILIKE .*ORDER BY match_rank desc,lower\(rn\.title\) asc,rn\.id asc LIMIT \$7`).
		WithArgs("开发", "开发", "开发", "%开发%", "%开发%", "%开发%", 20).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_title", "node_code", "title"}).
			AddRow("node-1", "req-1", "支付需求", "P3", "开发"))

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "开发", EntityTypes: []string{"node"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "node-1" || result.Entity.EntityType != "node" {
		t.Fatalf("result=%+v", result)
	}
	if result.Entity.Parent == nil || result.Entity.Parent.ID != "req-1" || result.Entity.Parent.Name != "支付需求" || result.Entity.SecondaryText != "P3" {
		t.Fatalf("entity=%+v", result.Entity)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResolveEntitiesDirectWorkItemQueryWithoutRequirementPreload(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	// T101（任务跳转报错）：SELECT 补了 rn.node_code，供前端拼 requirement_node_tasks 路由锚点。
	// REQ-3732 第 ⑦ 段：再补 wi.work_item_no。
	// **这条 WHERE 是预筛闸门**——少了 work_item_no，用 WI-38838 解析时这一行根本捞不回来，
	// 后面 Go 侧的 tier 判得再准也没用。打分档位也随之从 3/2/1 变成 4/3/2/1：
	// id 精确=4、编号精确=3、标题精确=2、其余=1，编号精确要压过标题恰好同名。
	mock.ExpectQuery(`(?is)SELECT wi\.id, wi\.requirement_id, r\.title AS requirement_title, wi\.title, wi\.status, rn\.node_code, wi\.work_item_no,\s*case when lower\(trim\(wi\.id::text\)\) = lower\(trim\(\$1\)\) then 4 when lower\(trim\(coalesce\(wi\.work_item_no, ''\)\)\) = lower\(trim\(\$2\)\) then 3 when lower\(trim\(wi\.title\)\) = lower\(trim\(\$3\)\) then 2.*FROM work_items AS wi.*JOIN requirements r ON r\.id::text = wi\.requirement_id.*LEFT JOIN requirement_nodes rn ON rn\.id::text = wi\.requirement_node_id.*wi\.id::text ILIKE .*wi\.title ILIKE .*wi\.status ILIKE .*coalesce\(wi\.work_item_no, ''\) ILIKE .*ORDER BY match_rank desc,lower\(wi\.title\) asc,wi\.id asc LIMIT \$8`).
		WithArgs("联调", "联调", "联调", "%联调%", "%联调%", "%联调%", "%联调%", 20).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_title", "title", "status", "node_code", "work_item_no"}).
			AddRow("work-1", "req-1", "支付需求", "联调验证", "in_progress", "design_3", "WI-34361"))

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "联调", EntityTypes: []string{"work_item"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "work-1" || result.Entity.EntityType != "work_item" {
		t.Fatalf("result=%+v", result)
	}
	if result.Entity.Parent == nil || result.Entity.Parent.ID != "req-1" || result.Entity.Parent.Name != "支付需求" || result.Entity.SecondaryText != "in_progress" {
		t.Fatalf("entity=%+v", result.Entity)
	}
	if result.Entity.NodeCode != "design_3" {
		t.Fatalf("expected node_code=design_3 (T101 anchor for requirement_node_tasks route), got %+v", result.Entity)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// T101（任务跳转报错）：走 fallback（非 directResolveAgentWorkItems）路径解析 work_item 时，
// 也要能批量换出 node_code——之前这条路径完全没有查询 requirement_nodes，NodeCode 恒为空，
// 导致跳转卡片拼不出 requirement_node_tasks 路由参数。
func TestResolveEntitiesWorkItemFallbackFillsNodeCodeFromRequirementNodes(t *testing.T) {
	requirement := &model.Requirements{Id: "req-1", Title: "支付需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows:     []*model.Requirements{requirement},
		findByID: map[string]*model.Requirements{"req-1": requirement},
	}
	workItems := &agentSearchWorkItemsModel{rowsByRequirement: map[string][]*model.WorkItems{
		"req-1": {{
			Id: "work-1", RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "requirement",
			Title: "联调验证", Status: "in_progress",
		}},
	}}
	nodes := &agentResolveNodesModel{findByID: map[string]*model.RequirementNodes{
		"node-1": {Id: "node-1", RequirementId: "req-1", NodeCode: "design_3"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements, WorkItemsModel: workItems, RequirementNodesModel: nodes,
	}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "联调", EntityTypes: []string{"work_item"}, RequirementID: "req-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "work-1" {
		t.Fatalf("result=%+v", result)
	}
	if result.Entity.NodeCode != "design_3" {
		t.Fatalf("expected node_code=design_3 from fallback path, got %+v", result.Entity)
	}
}

func TestResolveEntitiesRequirementScopeDoesNotRestrictCandidatesToExistingMembers(t *testing.T) {
	requirement := &model.Requirements{Id: "req-1", Title: "可见需求", CreatedBy: sql.NullString{String: "actor-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	userRows := make([]*model.UserDirectoryRow, 0, 21)
	for i := 1; i <= 21; i++ {
		userRows = append(userRows, &model.UserDirectoryRow{Users: model.Users{
			Id: fmt.Sprintf("user-%02d", i), UserKey: fmt.Sprintf("li-%02d", i), Username: fmt.Sprintf("李%02d", i), Status: "ACTIVE",
		}, RolesJSON: `[]`})
	}
	users := &agentSearchUsersModel{rows: userRows}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, UsersModel: users}})
	logicSvc.requirementMemberIDsLoader = func(*model.Requirements) (map[string]struct{}, error) {
		t.Fatal("assignment candidate resolution must not be restricted to existing requirement members")
		return nil, nil
	}

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "李21", EntityTypes: []string{"user"}, RequirementID: requirement.Id, Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "user-21" {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesRequirementUserScopeRejectsCombinedScopeMismatch(t *testing.T) {
	requirement := &model.Requirements{
		Id: "req-1", Title: "可见需求", ProjectId: sql.NullString{String: "project-a", Valid: true},
		CreatedBy: sql.NullString{String: "actor-1", Valid: true},
	}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	users := &agentSearchUsersModel{rows: []*model.UserDirectoryRow{{Users: model.Users{Id: "user-1", UserKey: "li", Username: "李明", Status: "ACTIVE"}, RolesJSON: `[]`}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, UsersModel: users}})
	logicSvc.requirementMemberIDsLoader = func(*model.Requirements) (map[string]struct{}, error) {
		t.Fatal("member loader must not run when the requirement did not survive combined scope")
		return nil, nil
	}

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "李", EntityTypes: []string{"user"}, RequirementID: requirement.Id, ProjectID: "project-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "not_found" || result.Entity != nil || len(result.Candidates) != 0 {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesRequirementUserScopeRejectsSpaceMismatch(t *testing.T) {
	requirement := &model.Requirements{
		Id: "req-1", Title: "可见需求", ProjectId: sql.NullString{String: "project-a", Valid: true},
		CreatedBy: sql.NullString{String: "actor-1", Valid: true},
	}
	requirements := &agentResolveRequirementsModel{
		rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement},
		spaceByID: map[string]string{requirement.Id: "space-a"},
	}
	users := &agentSearchUsersModel{rows: []*model.UserDirectoryRow{{Users: model.Users{Id: "user-1", UserKey: "li", Username: "李明", Status: "ACTIVE"}, RolesJSON: `[]`}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, UsersModel: users}})
	logicSvc.requirementMemberIDsLoader = func(*model.Requirements) (map[string]struct{}, error) {
		t.Fatal("member loader must not run when the requirement did not survive space scope")
		return nil, nil
	}

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "李", EntityTypes: []string{"user"}, RequirementID: requirement.Id, SpaceID: "space-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "not_found" || result.Entity != nil || len(result.Candidates) != 0 {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesExactUserNameOutranksSubstring(t *testing.T) {
	users := &agentSearchUsersModel{rows: []*model.UserDirectoryRow{
		{Users: model.Users{Id: "user-1", UserKey: "li.ming", Username: "李明", Status: "ACTIVE"}, RolesJSON: `[]`},
		{Users: model.Users{Id: "user-2", UserKey: "li.mingyuan", Username: "李明远", Status: "ACTIVE"}, RolesJSON: `[]`},
	}}
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: users}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{Query: "李明", EntityTypes: []string{"user"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "user-1" {
		t.Fatalf("result=%+v", result)
	}
}

func TestResolveEntitiesFindsExactUserBeyondSearchPageLimit(t *testing.T) {
	rows := make([]*model.UserDirectoryRow, 0, 301)
	for index := 0; index < 300; index++ {
		rows = append(rows, &model.UserDirectoryRow{
			Users:     model.Users{Id: fmt.Sprintf("user-%03d", index), UserKey: fmt.Sprintf("manager-%03d", index), Username: fmt.Sprintf("项目经理-%03d", index), Status: "ACTIVE"},
			RolesJSON: `[]`,
		})
	}
	rows = append(rows, &model.UserDirectoryRow{
		Users:     model.Users{Id: "user-target", UserKey: "project-manager-pm", Username: "项目经理-PM", Status: "ACTIVE"},
		RolesJSON: `[]`,
	})
	users := &agentSearchUsersModel{rows: rows}
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: users}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "项目经理-PM", EntityTypes: []string{"user"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != "user-target" {
		t.Fatalf("result=%+v", result)
	}
	if !users.lastCount.KeywordExact || users.lastCount.KeywordContains || users.lastFind.Limit != 0 {
		t.Fatalf("directory query must resolve against all keyword matches: count=%+v find=%+v", users.lastCount, users.lastFind)
	}
}

func TestResolveEntitiesKeepsReadableObjectsWhenBusinessScopeIsEmpty(t *testing.T) {
	requirement := &model.Requirements{Id: "req-visible", Title: "当前用户需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows:     []*model.Requirements{requirement},
		findByID: map[string]*model.Requirements{requirement.Id: requirement},
	}
	permissionData := map[string]interface{}{
		"authorized_business_ids": []string{},
		"authorized_space_ids":    []string{"space-1"},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissionData)
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}})

	result, err := logicSvc.ResolveEntities(&types.AgentEntityResolveRequest{
		Query: "当前用户", EntityTypes: []string{"requirement"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resolution != "resolved" || result.Entity == nil || result.Entity.ID != requirement.Id {
		t.Fatalf("result=%+v", result)
	}
}

func TestSearchUsersReturnsAllowlistedSummaryAndForwardsFilters(t *testing.T) {
	users := &agentSearchUsersModel{rows: []*model.UserDirectoryRow{
		{Users: model.Users{Id: "user-1", UserKey: "li.ming", Username: "李明", Department: sql.NullString{String: "研发", Valid: true}, Status: "ACTIVE", Extra: `{"token":"secret"}`}, RolesJSON: `[{"roleId":"role-fe","roleKey":"frontend"}]`},
		{Users: model.Users{Id: "user-2", UserKey: "li.hua", Username: "李华", Department: sql.NullString{String: "产品", Valid: true}, Status: "ACTIVE"}, RolesJSON: `[]`},
	}}
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: users}})

	result, err := logicSvc.SearchUsers(&types.AgentUserSearchRequest{
		Keyword: "李", RoleKey: "frontend", Status: "ACTIVE", Page: 1, PageSize: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 2 || result.Page != 1 || result.PageSize != 1 || len(result.Items) != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Items[0]
	if item.ID != "user-1" || item.Name != "李明" || item.Department != "研发" || !item.Assignable {
		t.Fatalf("item=%+v", item)
	}
	if len(item.Roles) != 1 || item.Roles[0].RoleKey != "frontend" {
		t.Fatalf("roles=%+v", item.Roles)
	}
	if users.lastCount.Keyword != "李" || users.lastCount.RoleKey != "frontend" || users.lastCount.Status != "ACTIVE" {
		t.Fatalf("filters=%+v", users.lastCount)
	}
	if users.lastFind.Offset != 0 || users.lastFind.Limit != 1 {
		t.Fatalf("find=%+v", users.lastFind)
	}
}

func TestSearchUsersProjectScopeDoesNotRequireExistingProjectMembership(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	users := &agentSearchUsersModel{rows: []*model.UserDirectoryRow{{
		Users: model.Users{
			Id: "user-outside", UserKey: "outside", Username: "项目外用户", Status: "ACTIVE",
		},
		RolesJSON: `[]`,
	}}}
	logicSvc.svcCtx.UsersModel = users
	mock.ExpectQuery(`(?is)select space_id from "projects" where id = \$1 and deleted_at is null`).
		WithArgs("project-1").
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("space-1"))

	result, err := logicSvc.SearchUsers(&types.AgentUserSearchRequest{
		Keyword: "项目外", ProjectID: "project-1", Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].ID != "user-outside" || !result.Items[0].Assignable {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSearchWorkItemsRejectsUnscopedAndUnsupportedFilters(t *testing.T) {
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	for name, request := range map[string]*types.AgentWorkItemSearchRequest{
		"unscoped":      {},
		"status":        {RequirementID: "req-1", Status: "secret"},
		"priority":      {RequirementID: "req-1", Priority: "P9"},
		"sort":          {RequirementID: "req-1", Sort: "extra_desc"},
		"page_size":     {RequirementID: "req-1", PageSize: 51},
		"negative_page": {RequirementID: "req-1", Page: -1},
		"time_range": {
			AssigneeUserID: "user-1", PlannedEndFrom: "2026-07-17", PlannedEndTo: "2026-07-16",
		},
		"datetime": {AssigneeUserID: "user-1", PlannedEndFrom: "2026-07-01T00:00:00Z"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := logicSvc.SearchWorkItems(request); !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestNormalizeAgentWorkItemSearchSupportsAssigneeAndPlannedEndFilters(t *testing.T) {
	request := &types.AgentWorkItemSearchRequest{
		AssigneeUserID: " user-1 ", OverdueOnly: true,
		PlannedEndFrom: "2026-07-01",
		PlannedEndTo:   "2026-07-16",
	}
	normalized, err := normalizeAgentWorkItemSearchRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	if normalized.AssigneeUserID != "user-1" || !normalized.OverdueOnly || normalized.PlannedEndFrom != "2026-07-01T00:00:00Z" || normalized.PlannedEndTo != "2026-07-16T23:59:59.999999Z" {
		t.Fatalf("normalized=%+v", normalized)
	}

	rangeOnly, err := normalizeAgentWorkItemSearchRequest(&types.AgentWorkItemSearchRequest{
		PlannedEndFrom: "2026-07-01", PlannedEndTo: "2026-07-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rangeOnly.PlannedEndFrom == "" || rangeOnly.PlannedEndTo == "" {
		t.Fatalf("range-only normalized=%+v", rangeOnly)
	}
}

func TestSearchWorkItemsExplicitAssigneeAndOverdueBuildsFilter(t *testing.T) {
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	requirement := &model.Requirements{Id: "req-visible", Title: "Visible", CreatedBy: sql.NullString{String: "viewer-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows:     []*model.Requirements{requirement},
		findByID: map[string]*model.Requirements{requirement.Id: requirement},
	}
	workItems := &agentSearchWorkItemsModel{rowsByRequirement: map[string][]*model.WorkItems{requirement.Id: {}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements, WorkItemsModel: workItems,
	}})
	logicSvc.now = func() time.Time { return now }

	if _, err := logicSvc.SearchWorkItems(&types.AgentWorkItemSearchRequest{
		AssigneeUserID: "user-1", OverdueOnly: true, PlannedEndFrom: "2026-07-01", PlannedEndTo: "2026-07-31",
	}); err != nil {
		t.Fatal(err)
	}
	if len(workItems.filters) != 1 {
		t.Fatalf("filters=%+v", workItems.filters)
	}
	filter := workItems.filters[0]
	if filter.AssigneeUserID != "user-1" || !filter.IncompleteOnly || filter.PlannedEndFrom == nil || !filter.PlannedEndFrom.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) || filter.PlannedEndTo == nil || !filter.PlannedEndTo.Equal(now) {
		t.Fatalf("filter=%+v", filter)
	}
}

func TestSearchWorkItemsAssigneeScopeIsTrimmedToReadableRequirements(t *testing.T) {
	now := time.Date(2026, 7, 14, 9, 30, 0, 0, time.UTC)
	visible := &model.Requirements{Id: "req-visible", Title: "Visible", Priority: "P0", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	hidden := &model.Requirements{Id: "22222222-2222-4222-8222-222222222222", Title: "Hidden", Priority: "P0", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows: []*model.Requirements{visible, hidden},
		findByID: map[string]*model.Requirements{
			visible.Id: visible,
			hidden.Id:  hidden,
		},
	}
	workItems := &agentSearchWorkItemsModel{rowsByRequirement: map[string][]*model.WorkItems{
		visible.Id: {{
			Id: "work-visible", RequirementId: visible.Id, RequirementNodeId: "node-visible", WorkItemType: "requirement",
			Title: "Visible title", AssigneeUserId: sql.NullString{String: "user-9", Valid: true}, Status: "pending",
			Extra: `{"artifact_body":"must-not-leak"}`, UpdatedAt: now,
		}},
		hidden.Id: {{
			Id: "work-hidden", RequirementId: hidden.Id, RequirementNodeId: "node-hidden", WorkItemType: "requirement",
			Title: "Hidden title", AssigneeUserId: sql.NullString{String: "user-9", Valid: true}, Status: "pending", UpdatedAt: now,
		}},
	}}
	nodes := &agentResolveNodesModel{rows: []*model.RequirementNodes{{Id: "node-visible", RequirementId: visible.Id, Title: "Build"}}}
	users := &agentAuditUsersModel{rows: []*model.Users{{Id: "user-9", Username: "Tyler-BE-WEB3"}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements, WorkItemsModel: workItems, RequirementNodesModel: nodes, UsersModel: users,
	}})

	result, err := logicSvc.SearchWorkItems(&types.AgentWorkItemSearchRequest{
		AssigneeUserID: "user-9", Status: "pending", Priority: "P0", Sort: "updated_at_desc", PageSize: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].ID != "work-visible" {
		t.Fatalf("result=%+v", result)
	}
	if result.Items[0].Priority != "P0" || result.Items[0].AssigneeName != "Tyler-BE-WEB3" || result.Items[0].Requirement.ID != visible.Id || result.Items[0].Node.ID != "node-visible" {
		t.Fatalf("item=%+v", result.Items[0])
	}
	if len(workItems.filters) != 1 || len(workItems.filters[0].RequirementIDs) != 1 || workItems.filters[0].RequirementIDs[0] != visible.Id || workItems.filters[0].AssigneeUserID != "user-9" {
		t.Fatalf("filters=%+v", workItems.filters)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"Hidden title", "work-hidden", "artifact_body", "must-not-leak", "extra"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("leaked %q: %s", forbidden, raw)
		}
	}
}

func TestSearchWorkItemsNodeScopeVerifiesParentRequirementVisibility(t *testing.T) {
	hidden := &model.Requirements{Id: "22222222-2222-4222-8222-222222222222", Title: "Hidden", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{
		rows: []*model.Requirements{hidden}, findByID: map[string]*model.Requirements{hidden.Id: hidden},
	}
	nodes := &agentResolveNodesModel{findByID: map[string]*model.RequirementNodes{
		"node-hidden": {Id: "node-hidden", RequirementId: hidden.Id, Title: "Hidden node"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements, RequirementNodesModel: nodes,
	}})

	if _, err := logicSvc.SearchWorkItems(&types.AgentWorkItemSearchRequest{NodeID: "node-hidden"}); !errors.Is(err, ErrAgentRequirementPermissionDenied) {
		t.Fatalf("err=%v", err)
	}
}

func TestAuditListRejectsInvalidScopePaginationAndTimeRange(t *testing.T) {
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	for name, request := range map[string]*types.AgentAuditSearchRequest{
		"unscoped":  {},
		"page_size": {RequirementID: "req-1", PageSize: 51},
		"reversed":  {RequirementID: "req-1", TimeFrom: "2026-07-02T00:00:00Z", TimeTo: "2026-07-01T00:00:00Z"},
		"too_wide":  {RequirementID: "req-1", TimeFrom: "2026-07-01T00:00:00Z", TimeTo: "2026-08-01T00:00:01Z"},
		"date_only": {RequirementID: "req-1", TimeFrom: "2026-07-01"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := logicSvc.SearchAuditLogs(request); !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestAuditListActionScopeAllowsReadableRequirementAndReturnsAllowlist(t *testing.T) {
	now := time.Date(2026, 7, 14, 9, 30, 0, 0, time.UTC)
	requirement := &model.Requirements{Id: "11111111-1111-4111-8111-111111111111", Title: "Visible", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	audits := &agentSearchAuditLogsModel{rows: []*model.AuditLogs{{
		Id: "audit-1", ResourceType: "REQUIREMENT", ResourceId: sql.NullString{String: requirement.Id, Valid: true},
		ActionType: "AGENT_REQUIREMENT_UPDATE", ActorId: sql.NullString{String: "user-2", Valid: true},
		ActorIp: sql.NullString{String: "127.0.0.1", Valid: true}, PrevState: `{"Authorization":"prev-secret"}`,
		Context:   `{"actionId":"act-1","sourceApp":"agent-mcp","executionStatus":"succeeded","resultSummary":"priority updated","changeRecords":[{"field":"priority","before":"P2","after":"P1"},{"field":"Authorization","before":"Bearer old-secret","after":"Bearer new-secret"},{"field":"headers.x-token","before":"old","after":"new"},{"field":"description","before":{"text":"old","token":"nested-secret","nested":{"permission_rules":["secret-rule"],"value":"safe"}},"after":{"text":"new"}}],"Authorization":"Bearer secret","token":"secret","headers":{"x":"secret"},"permission_rules":["admin"]}`,
		CreatedAt: now,
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	users := &agentAuditUsersModel{rows: []*model.Users{{Id: "user-2", Username: "Operator"}}}
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: audits, UsersModel: users}})

	result, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{ActionID: "act-1", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Items[0]
	if item.ID != "audit-1" || item.Resource.Type != "requirement" || item.Resource.ID != requirement.Id || item.Operator.ID != "user-2" || item.Operator.Name != "Operator" {
		t.Fatalf("item=%+v", item)
	}
	if item.Action != "AGENT_REQUIREMENT_UPDATE" || item.Source != "agent-mcp" || item.ExecutionStatus != "succeeded" || item.ResultSummary != "priority updated" || len(item.ChangeRecords) != 2 {
		t.Fatalf("item=%+v", item)
	}
	if item.Time != now.Format(time.RFC3339) {
		t.Fatalf("time=%q", item.Time)
	}
	if audits.countCalls != 0 {
		t.Fatalf("countCalls=%d", audits.countCalls)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"Authorization", "secret", "headers", "permission_rules", "prev_state", "actor_ip", "context"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("leaked %q: %s", forbidden, raw)
		}
	}
}

func TestAuditListActionScopePageAfterFilterMismatchReturnsZeroTotal(t *testing.T) {
	now := time.Date(2026, 7, 14, 9, 30, 0, 0, time.UTC)
	requirement := &model.Requirements{Id: "11111111-1111-4111-8111-111111111111", Title: "Visible", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	audits := &agentSearchAuditLogsModel{rows: []*model.AuditLogs{{
		Id: "audit-1", ResourceType: "REQUIREMENT", ResourceId: sql.NullString{String: requirement.Id, Valid: true},
		ActionType: "AGENT_REQUIREMENT_UPDATE", ActorId: sql.NullString{String: "user-2", Valid: true},
		Context:   `{"actionId":"act-1","sourceApp":"agent-mcp","executionStatus":"succeeded","resultSummary":"priority updated","changeRecords":[]}`,
		CreatedAt: now,
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: audits}})

	result, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{ActionID: "act-1", Action: "AGENT_REQUIREMENT_CREATE", Page: 2, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 0 || len(result.Items) != 0 {
		t.Fatalf("result=%+v", result)
	}
}

func TestAuditListRequirementScopeIncludesRelatedAgentResources(t *testing.T) {
	requirement := &model.Requirements{Id: "11111111-1111-4111-8111-111111111111", Title: "Visible", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	audits := &agentSearchAuditLogsModel{rows: []*model.AuditLogs{{
		Id: "audit-node", ResourceType: "NODE", ResourceId: sql.NullString{String: "node-1", Valid: true},
		ActionType: "AGENT_NODE_COMPLETE", ActorId: sql.NullString{String: "user-1", Valid: true},
		Context:   `{"requirementId":"11111111-1111-4111-8111-111111111111","actionId":"act-node","sourceApp":"agent-mcp","executionStatus":"succeeded","resultSummary":"node.complete succeeded","changeRecords":[]}`,
		CreatedAt: time.Date(2026, 7, 16, 9, 0, 0, 0, time.UTC),
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: audits}})

	result, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{RequirementID: "11111111-1111-4111-8111-111111111111", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].Resource.Type != "node" {
		t.Fatalf("result=%+v", result)
	}
	if audits.countFilter.RequirementID != "11111111-1111-4111-8111-111111111111" || audits.countFilter.ResourceType != "" || audits.countFilter.ResourceID != "" {
		t.Fatalf("filter=%+v", audits.countFilter)
	}
}

func TestAuditListRequirementScopeDirectPathUsesSQLFastPath(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	operatorID := "11111111-1111-1111-1111-111111111111"
	logicSvc.svcCtx.RequirementsModel = &agentResolveRequirementsModel{findByID: map[string]*model.Requirements{
		"11111111-1111-4111-8111-111111111111": {Id: "11111111-1111-4111-8111-111111111111", Title: "Visible"},
	}}
	logicSvc.svcCtx.AuditLogsModel = nil
	logicSvc.svcCtx.UsersModel = &agentAuditUsersModel{rows: []*model.Users{{Id: operatorID, Username: "Operator"}}}

	mock.ExpectQuery(`(?is)select count\(\*\) from audit_logs AS al where .*context ->> 'requirementId' = \$1.*resource_type = 'NODE'.*EXISTS \(.*requirement_nodes rn.*resource_type = 'WORK_ITEM'.*EXISTS \(.*work_items wi.*resource_type = 'BUG'.*EXISTS \(.*bugs b.*action_type = \$6.*actor_id = \$7.*created_at >= \$8.*created_at <= \$9.*`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?is)select al\.\* from audit_logs AS al where .*context ->> 'requirementId' = \$1.*order by al\.created_at desc.*limit \$10`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "NODE", "node-1", "AGENT_NODE_COMPLETE", operatorID, "", "", "", `{"requirementId":"11111111-1111-4111-8111-111111111111","sourceApp":"agent-mcp","executionStatus":"succeeded","resultSummary":"done","changeRecords":[]}`, time.Date(2026, 7, 16, 9, 0, 0, 0, time.UTC)))

	result, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{
		RequirementID: "11111111-1111-4111-8111-111111111111", Action: "AGENT_NODE_COMPLETE", OperatorUserID: operatorID,
		TimeFrom: "2026-07-16T00:00:00Z", TimeTo: "2026-07-17T00:00:00Z", Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].Resource.Type != "node" || result.Items[0].Operator.Name != "Operator" {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeAgentAuditChangeRecordsUsesCanonicalSensitiveFieldBoundaries(t *testing.T) {
	sensitiveFields := []string{
		"Authorization", "ACCESS-TOKEN", "refresh token", "auth.token", "Bearer/Token", "x_token", "confirmationToken", "service-token",
		"request-header", "response.headers", "metadata.permission-rule", "Permission Rules", "raw.context", "RAW Context", "prev state", "prev-state", "PREV/STATE",
	}
	records := make([]types.AgentChangeRecord, 0, len(sensitiveFields)+3)
	for _, field := range sensitiveFields {
		records = append(records, types.AgentChangeRecord{Field: field, Before: "secret", After: "secret"})
	}
	records = append(records,
		types.AgentChangeRecord{Field: "token_count", Before: 1, After: 2},
		types.AgentChangeRecord{Field: "header_color", Before: "red", After: "blue"},
		types.AgentChangeRecord{Field: "authorization_status", Before: "pending", After: "approved"},
	)

	got := sanitizeAgentAuditChangeRecords(records)
	if len(got) != 3 || got[0].Field != "token_count" || got[1].Field != "header_color" || got[2].Field != "authorization_status" {
		t.Fatalf("records=%+v", got)
	}
}

func TestSanitizeAgentAuditChangeRecordsRecursesThroughMapsAndArrays(t *testing.T) {
	records := []types.AgentChangeRecord{{
		Field: "description",
		Before: map[string]any{
			"Permission Rule":      "secret-rule",
			"raw.context":          "secret-context",
			"PREV/STATE":           "secret-state",
			"token_count":          2,
			"header_color":         "blue",
			"authorization_status": "approved",
			"nested": []any{
				map[string]any{"metadata.permission-rule": "nested-rule", "access-token": "nested-token", "safe": "visible"},
				[]any{map[string]any{"Raw Context": "deep-context", "value": "deep-visible"}},
			},
		},
		After: map[string]any{
			"permission_rules": "after-rule",
			"rawContext":       "after-context",
			"prevState":        "after-state",
			"safe":             "after-visible",
			"nested": []any{
				map[string]any{"permission-rule": "after-kebab-rule", "RAW.CONTEXT": "after-dot-context", "prev state": "after-space-state", "visible": "after-array-visible"},
				[]any{map[string]any{"prev-state": "after-kebab-state", "prev/state": "after-slash-state", "header_color": "green"}},
			},
		},
	}}

	got := sanitizeAgentAuditChangeRecords(records)
	payload, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(payload)
	for _, forbidden := range []string{"secret-rule", "secret-context", "secret-state", "nested-rule", "nested-token", "deep-context", "after-rule", "after-context", "after-state", "after-kebab-rule", "after-dot-context", "after-space-state", "after-kebab-state", "after-slash-state"} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("leaked %q: %s", forbidden, serialized)
		}
	}
	for _, required := range []string{"token_count", "header_color", "authorization_status", "visible", "deep-visible", "after-visible", "after-array-visible", "green"} {
		if !strings.Contains(serialized, required) {
			t.Fatalf("removed safe value %q: %s", required, serialized)
		}
	}
}

func TestAuditListActionScopeHidesUnreadableTargetExistence(t *testing.T) {
	requirement := &model.Requirements{Id: "22222222-2222-4222-8222-222222222222", Title: "Hidden", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	audits := &agentSearchAuditLogsModel{rows: []*model.AuditLogs{{
		Id: "audit-hidden", ResourceType: "REQUIREMENT", ResourceId: sql.NullString{String: requirement.Id, Valid: true},
		ActorId: sql.NullString{String: "user-2", Valid: true}, Context: `{"actionId":"act-hidden"}`,
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: audits}})

	if _, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{ActionID: "act-hidden"}); !errors.Is(err, ErrAgentActionNotFound) {
		t.Fatalf("err=%v", err)
	}
}

func TestAuditListRequirementScopeChecksVisibilityBeforeAuditAvailability(t *testing.T) {
	requirement := &model.Requirements{Id: "22222222-2222-4222-8222-222222222222", Title: "Hidden", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}})

	if _, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{RequirementID: requirement.Id}); !errors.Is(err, ErrAgentRequirementPermissionDenied) {
		t.Fatalf("err=%v", err)
	}
}

func TestAuditListActionScopeAllowsOriginalActorWithoutRequirementVisibility(t *testing.T) {
	requirement := &model.Requirements{Id: "22222222-2222-4222-8222-222222222222", Title: "Hidden", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &agentResolveRequirementsModel{rows: []*model.Requirements{requirement}, findByID: map[string]*model.Requirements{requirement.Id: requirement}}
	audits := &agentSearchAuditLogsModel{rows: []*model.AuditLogs{{
		Id: "audit-own", ResourceType: "REQUIREMENT", ResourceId: sql.NullString{String: requirement.Id, Valid: true},
		ActionType: "UPDATE", ActorId: sql.NullString{String: "user-1", Valid: true}, Context: `{"actionId":"act-own"}`,
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: audits}})

	result, err := logicSvc.SearchAuditLogs(&types.AgentAuditSearchRequest{ActionID: "act-own"})
	if err != nil || result.Total != 1 || len(result.Items) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestLoadRequirementContextSectionsReturnsAllowlistedStableRows(t *testing.T) {
	now := time.Date(2026, 7, 14, 9, 30, 0, 0, time.UTC)
	nodes := &requirementContextNodesModel{rows: []*model.RequirementNodes{{
		Id: "node-1", RequirementId: "req-1", RequirementPhaseId: "phase-1",
		NodeCode: "design", Title: "Design", Description: sql.NullString{String: "Safe summary", Valid: true},
		RoleId: "role-1", AssigneeUserId: sql.NullString{String: "user-1", Valid: true}, Status: "active",
		InputContext: `{"token":"secret"}`, Extra: `{"permission_groups":["secret"]}`, UpdatedAt: now,
	}}}
	workItems := &requirementContextWorkItemsModel{rows: []*model.WorkItems{{
		Id: "work-1", RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "task",
		Title: "Implement", AssigneeUserId: sql.NullString{String: "user-2", Valid: true}, Status: "in_progress",
		Extra: `{"artifact_body":"secret"}`, UpdatedAt: now,
	}}}
	auditRows := make([]*model.AuditLogs, 0, 25)
	for i := 0; i < 25; i++ {
		auditRows = append(auditRows, &model.AuditLogs{
			Id: fmt.Sprintf("audit-%02d", i), ResourceType: "REQUIREMENT",
			ResourceId: sql.NullString{String: "req-1", Valid: true}, ActionType: "UPDATE",
			ActorId: sql.NullString{String: "user-3", Valid: true}, ActorName: sql.NullString{String: "Actor", Valid: true},
			Context: `{"token":"secret","raw":"context"}`, PrevState: `{"artifact_body":"secret"}`,
			CreatedAt: now.Add(-time.Duration(i) * time.Minute),
		})
	}
	audits := &requirementContextAuditLogsModel{rows: auditRows}
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementNodesModel: nodes,
		WorkItemsModel:        workItems,
		AuditLogsModel:        audits,
	}}}
	result := mapAgentRequirementContext(&types.LifecycleRequirement{ID: "req-1", Phases: []types.LifecyclePhase{{
		ID: "phase-1", PhaseCode: "DESIGN", PhaseName: "Design", Cards: []types.LifecyclePhaseCard{},
	}}})

	if err := l.loadRequirementContextSections("req-1", []string{"nodes", "work_items", "recent_changes"}, result); err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != 1 || result.Nodes[0].ID != "node-1" || result.Nodes[0].Title != "Design" {
		t.Fatalf("nodes=%+v", result.Nodes)
	}
	if result.Nodes[0].PhaseCode != "DESIGN" {
		t.Fatalf("node phase_code=%q, want DESIGN", result.Nodes[0].PhaseCode)
	}
	if len(result.WorkItems) != 1 || result.WorkItems[0].ID != "work-1" || result.WorkItems[0].NodeID != "node-1" {
		t.Fatalf("work_items=%+v", result.WorkItems)
	}
	if len(result.RecentChanges) != 20 || result.RecentChanges[0].ID != "audit-00" {
		t.Fatalf("recent_changes=%+v", result.RecentChanges)
	}
	if result.RecentChanges[0].CreatedAt != "2026-07-14T09:30:00Z" {
		t.Fatalf("created_at=%q, want RFC3339", result.RecentChanges[0].CreatedAt)
	}
	if workItems.lastFilter.RequirementID != "req-1" || workItems.lastLimit != agentRequirementContextMaxWorkItems+1 || audits.lastFilter.RequirementID != "req-1" || audits.lastFilter.ResourceType != "" || audits.lastLimit != 20 {
		t.Fatalf("work_filter=%+v audit_filter=%+v limit=%d", workItems.lastFilter, audits.lastFilter, audits.lastLimit)
	}
	if result.Blockers == nil {
		t.Fatal("unrequested blockers must remain a non-null empty array")
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"permission_groups", "artifact_body", `\"token\"`, `\"raw\"`} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("leaked %q: %s", forbidden, raw)
		}
	}
}

func TestLoadRequirementContextSectionsRejectsOversizedWorkItemSet(t *testing.T) {
	rows := make([]*model.WorkItems, agentRequirementContextMaxWorkItems+1)
	for index := range rows {
		rows[index] = &model.WorkItems{Id: fmt.Sprintf("work-%d", index), RequirementId: "req-1"}
	}
	workItems := &requirementContextWorkItemsModel{rows: rows}
	logicSvc := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		WorkItemsModel: workItems,
	}}}
	result := &types.AgentRequirementContextResponse{}

	err := logicSvc.loadRequirementContextSections("req-1", []string{"work_items"}, result)
	if !errors.Is(err, ErrAgentResponseTooLarge) {
		t.Fatalf("err=%v", err)
	}
}

func TestLoadRequirementContextSectionsSkipsUnrequestedSources(t *testing.T) {
	nodes := &requirementContextNodesModel{rows: []*model.RequirementNodes{{Id: "node-1"}}}
	workItems := &requirementContextWorkItemsModel{}
	audits := &requirementContextAuditLogsModel{}
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementNodesModel: nodes, WorkItemsModel: workItems, AuditLogsModel: audits,
	}}}
	result := mapAgentRequirementContext(nil)

	if err := l.loadRequirementContextSections("req-1", []string{"nodes"}, result); err != nil {
		t.Fatal(err)
	}
	if nodes.calls != 1 || workItems.calls != 0 || audits.calls != 0 {
		t.Fatalf("calls nodes=%d work_items=%d audits=%d", nodes.calls, workItems.calls, audits.calls)
	}
	if result.WorkItems == nil || result.RecentChanges == nil {
		t.Fatalf("unrequested arrays must be non-null: %+v", result)
	}
}

func TestLoadRequirementContextSectionsUsesDirectRecentChangesQuery(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logicSvc.svcCtx.AuditLogsModel = nil

	mock.ExpectQuery(`(?is)SELECT al\.\* FROM audit_logs AS al WHERE \(.*al\.context ->> 'requirementId' = \$1.*al\.resource_type = 'REQUIREMENT'.*al\.resource_id::text = \$2.*requirement_nodes rn.*rn\.requirement_id::text = \$3.*work_items wi.*wi\.requirement_id::text = \$4.*bugs b.*b\.requirement_id::text = \$5.*\) ORDER BY al\.created_at desc LIMIT \$6`).
		WithArgs("req-1", "req-1", "req-1", "req-1", "req-1", 20).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "REQUIREMENT", "req-1", "UPDATE", "user-1", "操作人", nil, `{}`, `{}`, time.Date(2026, 8, 3, 8, 0, 0, 0, time.UTC)))

	result := mapAgentRequirementContext(nil)
	if err := logicSvc.loadRequirementContextSections("req-1", []string{"recent_changes"}, result); err != nil {
		t.Fatal(err)
	}
	if len(result.RecentChanges) != 1 || result.RecentChanges[0].ID != "audit-1" || result.RecentChanges[0].ActorName != "操作人" {
		t.Fatalf("recent_changes=%+v", result.RecentChanges)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRequirementContextSectionsUsesDirectNodeAndWorkItemQueries(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logicSvc.svcCtx.RequirementNodesModel = nil
	logicSvc.svcCtx.WorkItemsModel = nil

	mock.ExpectQuery(`(?is)SELECT rn\.id, rn\.requirement_id, rn\.requirement_phase_id, rn\.role_id, rn\.assignee_user_id,\s*rn\.node_code, rn\.title, rn\.description, rn\.status, rn\.sort_order, rn\.can_skip,\s*rn\.planned_start_at, rn\.planned_end_at, rn\.started_at, rn\.completed_at, rn\.updated_at FROM requirement_nodes AS rn WHERE rn\.requirement_id = \$1 AND rn\.deleted_at IS NULL ORDER BY rn\.requirement_phase_id asc, rn\.sort_order asc`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_phase_id", "role_id", "assignee_user_id", "node_code", "title", "description", "status", "sort_order", "can_skip", "planned_start_at", "planned_end_at", "started_at", "completed_at", "updated_at"}).
			AddRow("node-1", "req-1", "phase-1", "role-1", "user-1", "P3", "设计", "摘要", "active", 1, true, nil, nil, nil, nil, time.Date(2026, 8, 3, 8, 0, 0, 0, time.UTC)))
	mock.ExpectQuery(`(?is)SELECT wi\.id, wi\.requirement_id, wi\.requirement_node_id, wi\.work_item_type, wi\.title,\s*wi\.assignee_user_id, wi\.status, wi\.planned_start_at, wi\.planned_end_at,\s*wi\.estimate_days, wi\.started_at, wi\.completed_at, wi\.updated_at FROM work_items AS wi WHERE wi\.requirement_id = \$1 AND wi\.deleted_at IS NULL ORDER BY wi\.created_at asc, wi\.id asc LIMIT \$2`).
		WithArgs("req-1", agentRequirementContextMaxWorkItems+1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "work_item_type", "title", "assignee_user_id", "status", "planned_start_at", "planned_end_at", "estimate_days", "started_at", "completed_at", "updated_at"}).
			AddRow("work-1", "req-1", "node-1", "task", "实现", "user-2", "in_progress", nil, nil, "2", nil, nil, time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)))

	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id in \(\$1\) and deleted_at is null order by created_at desc`).
		WithArgs("user-2").WillReturnRows(sqlmock.NewRows([]string{"id", "user_key", "username", "avatar_url", "department", "status", "last_login_at", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra"}).AddRow("user-2", "bill", "Bill-BE-TST", nil, nil, "ACTIVE", nil, time.Now(), time.Now(), nil, nil, nil, "{}"))

	result := mapAgentRequirementContext(&types.LifecycleRequirement{Phases: []types.LifecyclePhase{{ID: "phase-1", PhaseCode: "DESIGN", PhaseName: "设计"}}})
	if err := logicSvc.loadRequirementContextSections("req-1", []string{"nodes", "work_items"}, result); err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != 1 || result.Nodes[0].ID != "node-1" || result.Nodes[0].PhaseCode != "DESIGN" {
		t.Fatalf("nodes=%+v", result.Nodes)
	}
	if len(result.WorkItems) != 1 || result.WorkItems[0].ID != "work-1" || result.WorkItems[0].RequirementID != "req-1" || result.WorkItems[0].NodeID != "node-1" {
		t.Fatalf("work_items=%+v", result.WorkItems)
	}
	if result.WorkItems[0].AssigneeName != "Bill-BE-TST" {
		t.Fatal(result.WorkItems[0])
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRequirementContextSectionsRejectsUnknownSection(t *testing.T) {
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{}}
	err := l.loadRequirementContextSections("req-1", []string{"raw_extra"}, mapAgentRequirementContext(nil))
	if err == nil || !strings.Contains(err.Error(), "include_sections") {
		t.Fatalf("err=%v", err)
	}
}

func TestDirectReadableRequirementConditionGuardsLegacyMemberJSONTypes(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{})

	condition, args, err := logicSvc.directReadableRequirementCondition("req")
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		"jsonb_typeof(req.extra::jsonb #> '{lifecycle,members}') = 'array'",
		"jsonb_typeof(role_group -> 'users') = 'array'",
		"ELSE '[]'::jsonb",
	} {
		if !strings.Contains(condition, fragment) {
			t.Fatalf("condition missing %q: %s", fragment, condition)
		}
	}
	if len(args) != 8 {
		t.Fatalf("args=%v", args)
	}
}

func TestMapAgentBlockersUsesStableNodeIDs(t *testing.T) {
	got := mapAgentBlockers(&model.WorkItems{Id: "work-1", Title: "Implement"}, []types.BlockedByNode{{
		NodeId: "node-1", NodeName: "Design", Status: "active",
	}})
	if len(got) != 1 || got[0].ID != "node-1" || got[0].Type != "node" || !strings.Contains(got[0].Reason, "work-1") {
		t.Fatalf("blockers=%+v", got)
	}
}

func TestLoadRequirementContextBlockersUsesLifecycleReadiness(t *testing.T) {
	nodes := &requirementContextNodesModel{
		rows: []*model.RequirementNodes{
			{Id: "node-1", RequirementId: "req-1", RequirementPhaseId: "phase-1", Title: "Design", Status: "active", SortOrder: 1},
			{Id: "node-2", RequirementId: "req-1", RequirementPhaseId: "phase-1", Title: "开发实现", Status: "pending", SortOrder: 2},
		},
	}
	workItems := &requirementContextWorkItemsModel{rows: []*model.WorkItems{{
		Id: "work-1", RequirementId: "req-1", RequirementNodeId: "node-2", WorkItemType: "task", Status: "pending",
	}}}
	phases := &requirementContextPhasesModel{rows: []*model.RequirementPhases{{Id: "phase-1", RequirementId: "req-1", PhaseOrder: 1}}}
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementNodesModel:  nodes,
		RequirementPhasesModel: phases,
		WorkItemsModel:         workItems,
	}}}
	result := mapAgentRequirementContext(nil)

	if err := l.loadRequirementContextSections("req-1", []string{"blockers"}, result); err != nil {
		t.Fatal(err)
	}
	if len(result.Blockers) != 1 || result.Blockers[0].ID != "node-1" || result.Blockers[0].Type != "node" {
		t.Fatalf("blockers=%+v", result.Blockers)
	}
	if nodes.calls != 1 || phases.calls != 1 || nodes.findOneCalls != 0 || nodes.prevCalls != 0 || phases.prevCalls != 0 {
		t.Fatalf("expected batched blocker path, got nodes.calls=%d phases.calls=%d findOne=%d prevNodes=%d prevPhases=%d", nodes.calls, phases.calls, nodes.findOneCalls, nodes.prevCalls, phases.prevCalls)
	}
	if result.Nodes == nil || len(result.Nodes) != 0 || result.WorkItems == nil || len(result.WorkItems) != 0 {
		t.Fatalf("unrequested sections changed: nodes=%+v work_items=%+v", result.Nodes, result.WorkItems)
	}
}

func TestLoadRequirementContextBlockersIgnoresBlockedStatusWithoutReadinessBlockers(t *testing.T) {
	nodes := &requirementContextNodesModel{rows: []*model.RequirementNodes{{
		Id: "node-1", RequirementId: "req-1", RequirementPhaseId: "phase-1", Title: "开发实现", SortOrder: 1,
	}}}
	workItems := &requirementContextWorkItemsModel{rows: []*model.WorkItems{{
		Id: "work-1", RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "task", Status: "blocked",
	}}}
	phases := &requirementContextPhasesModel{rows: []*model.RequirementPhases{{Id: "phase-1", RequirementId: "req-1", PhaseOrder: 1}}}
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementNodesModel: nodes, RequirementPhasesModel: phases, WorkItemsModel: workItems,
	}}}
	result := mapAgentRequirementContext(nil)

	if err := l.loadRequirementContextSections("req-1", []string{"blockers"}, result); err != nil {
		t.Fatal(err)
	}
	if len(result.Blockers) != 0 {
		t.Fatalf("blocked status must not invent blockers outside lifecycle readiness: %+v", result.Blockers)
	}
}

func TestGetRequirementContextSkipsUnrequestedMemberSource(t *testing.T) {
	memberErr := errors.New("member source unavailable")
	participants := &requirementContextParticipantsModel{err: memberErr}
	requirements := newFakeRequirementsModel()
	// 真实需求行都带 requirement_no；fake 补上它，编号解析才能把 "req-1" 认回这一行。
	requirements.seed(&model.Requirements{Id: "req-1", RequirementNo: "REQ-1", Title: "Requirement", Extra: `{}`})
	nodes := &requirementContextNodesModel{rows: []*model.RequirementNodes{}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirements,
		RequirementParticipantsModel: participants,
		RequirementNodesModel:        nodes,
		UsersModel:                   &requirementContextUsersModel{},
		RolesModel:                   &requirementContextRolesModel{},
	}}

	result, err := NewAgentMCPLogic(ctx, svcCtx).GetRequirementContext("req-1", []string{"nodes"})
	if err != nil {
		t.Fatalf("nodes-only context must ignore member source error: %v", err)
	}
	if participants.calls != 0 {
		t.Fatalf("unrequested member source calls=%d", participants.calls)
	}
	if result.Members == nil || len(result.Members) != 0 {
		t.Fatalf("members=%+v", result.Members)
	}
}

func TestGetRequirementContextLoadsRequestedMembersAndPropagatesFailure(t *testing.T) {
	memberErr := errors.New("member source unavailable")
	participants := &requirementContextParticipantsModel{err: memberErr}
	requirements := newFakeRequirementsModel()
	// 真实需求行都带 requirement_no；fake 补上它，编号解析才能把 "req-1" 认回这一行。
	requirements.seed(&model.Requirements{Id: "req-1", RequirementNo: "REQ-1", Title: "Requirement", Extra: `{}`})
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirements,
		RequirementParticipantsModel: participants,
		UsersModel:                   &requirementContextUsersModel{},
		RolesModel:                   &requirementContextRolesModel{},
	}}

	_, err := NewAgentMCPLogic(ctx, svcCtx).GetRequirementContext("req-1", []string{"members"})
	if !errors.Is(err, memberErr) {
		t.Fatalf("err=%v", err)
	}
	if participants.calls != 1 {
		t.Fatalf("requested member source calls=%d", participants.calls)
	}
}

func TestGetRequirementContextChecksPermissionBeforeMemberSource(t *testing.T) {
	participants := &requirementContextParticipantsModel{err: errors.New("member source must not be called")}
	requirements := newFakeRequirementsModel()
	// 真实需求行都带 requirement_no；fake 补上它，编号解析才能把 "req-1" 认回这一行。
	requirements.seed(&model.Requirements{Id: "req-1", RequirementNo: "REQ-1", Title: "Requirement", Extra: `{}`})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirements,
		RequirementParticipantsModel: participants,
		UsersModel:                   &requirementContextUsersModel{},
		RolesModel:                   &requirementContextRolesModel{},
	}}

	_, err := NewAgentMCPLogic(context.Background(), svcCtx).GetRequirementContext("req-1", []string{"members"})
	if err == nil || err.Error() != "user not authenticated" {
		t.Fatalf("err=%v", err)
	}
	if participants.calls != 0 {
		t.Fatalf("member source called before permission completed: %d", participants.calls)
	}
}

func TestDirectRequirementContextMembersReturnsJoinedMembers(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)select r\.id AS role_id, r\.role_key, r\.name AS role_name,.*from requirement_participants AS rp.*where rp\.requirement_id = \$1 AND rp\.deleted_at IS NULL.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name", "member_type", "department", "user_id", "username", "role_sort_order", "participant_sort_order"}).
			AddRow("role-fe", "FE", "前端", "MEMBER", "研发", "user-1", "李明", 1, 1).
			AddRow("role-fe", "FE", "前端", "MEMBER", "产品", "user-2", "李华", 1, 2))
	mock.ExpectQuery(`(?is)select "extra" from "requirements" where id = \$1 AND deleted_at IS NULL.*`).
		WithArgs("req-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"extra"}).AddRow(`{"lifecycle":{"members":[]}}`))

	members, used, err := logicSvc.directRequirementContextMembers("req-1")
	if err != nil {
		t.Fatal(err)
	}
	if !used {
		t.Fatal("expected direct member path")
	}
	if len(members) != 1 || members[0].RoleKey != "FE" || len(members[0].Users) != 2 {
		t.Fatalf("members=%+v", members)
	}
	if members[0].Users[0].ID != "user-1" || members[0].Users[0].Name != "李明" || members[0].Users[0].Department != "研发" {
		t.Fatalf("members=%+v", members)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDirectRequirementContextMembersIncludesExtraOnlyMembers(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)select r\.id AS role_id, r\.role_key, r\.name AS role_name,.*from requirement_participants AS rp.*where rp\.requirement_id = \$1 AND rp\.deleted_at IS NULL.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name", "member_type", "department", "user_id", "username", "role_sort_order", "participant_sort_order"}))
	mock.ExpectQuery(`(?is)select "extra" from "requirements" where id = \$1 AND deleted_at IS NULL.*`).
		WithArgs("req-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"extra"}).AddRow(`{"lifecycle":{"members":[{"roleKey":"QA","memberType":"MEMBER","users":["user-3","user-4"]}]}}`))

	members, used, err := logicSvc.directRequirementContextMembers("req-1")
	if err != nil {
		t.Fatal(err)
	}
	if !used {
		t.Fatal("expected direct member path")
	}
	if len(members) != 1 || members[0].RoleKey != "QA" || len(members[0].Users) != 2 {
		t.Fatalf("members=%+v", members)
	}
	if members[0].Users[0].ID != "user-3" || members[0].Users[1].ID != "user-4" {
		t.Fatalf("members=%+v", members)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDirectRequirementContextMembersIgnoresMalformedLegacyExtra(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)select r\.id AS role_id, r\.role_key, r\.name AS role_name,.*from requirement_participants AS rp.*where rp\.requirement_id = \$1 AND rp\.deleted_at IS NULL.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name", "member_type", "department", "user_id", "username", "role_sort_order", "participant_sort_order"}).
			AddRow("role-fe", "FE", "前端", "MEMBER", "研发", "user-1", "李明", 1, 1))
	mock.ExpectQuery(`(?is)select "extra" from "requirements" where id = \$1 AND deleted_at IS NULL.*`).
		WithArgs("req-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"extra"}).AddRow(`{"lifecycle":{"members":"broken"}}`))

	members, used, err := logicSvc.directRequirementContextMembers("req-1")
	if err != nil {
		t.Fatal(err)
	}
	if !used || len(members) != 1 || members[0].RoleKey != "FE" || len(members[0].Users) != 1 || members[0].Users[0].ID != "user-1" {
		t.Fatalf("members=%+v used=%v", members, used)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDirectRequirementContextMembersRejectsMalformedExtraWithoutCanonicalMembers(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)select r\.id AS role_id, r\.role_key, r\.name AS role_name,.*from requirement_participants AS rp.*where rp\.requirement_id = \$1 AND rp\.deleted_at IS NULL.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name", "member_type", "department", "user_id", "username", "role_sort_order", "participant_sort_order"}))
	mock.ExpectQuery(`(?is)select "extra" from "requirements" where id = \$1 AND deleted_at IS NULL.*`).
		WithArgs("req-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"extra"}).AddRow(`{"lifecycle":{"members":"broken"}}`))

	if _, _, err := logicSvc.directRequirementContextMembers("req-1"); err == nil {
		t.Fatal("expected malformed sole member source to preserve the legacy parse error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// T49（BUG-1774）：需求的"业务线"对 Agent 来说以主导业务线为准，发起业务线只在主导为空时
// 兜底——QC 实测 REQ-1870 主导=技术基建、发起=空，此前一直读发起导致模型误判"业务线为空"。
func TestResolveAgentRequirementBusinessPrefersLeadBusiness(t *testing.T) {
	cases := []struct {
		name             string
		businessID       string
		businessName     string
		leadBusinessID   string
		leadBusinessName string
		wantID           string
		wantName         string
	}{
		{
			name:       "lead set, initiating empty — REQ-1870 pattern",
			businessID: "", businessName: "",
			leadBusinessID: "lead-1", leadBusinessName: "技术基建",
			wantID: "lead-1", wantName: "技术基建",
		},
		{
			name:       "both set — lead wins",
			businessID: "init-1", businessName: "发起业务线",
			leadBusinessID: "lead-1", leadBusinessName: "主导业务线",
			wantID: "lead-1", wantName: "主导业务线",
		},
		{
			name:       "lead empty, initiating set — falls back",
			businessID: "init-1", businessName: "发起业务线",
			leadBusinessID: "", leadBusinessName: "",
			wantID: "init-1", wantName: "发起业务线",
		},
		{
			name:       "both empty — genuinely no business line",
			businessID: "", businessName: "",
			leadBusinessID: "", leadBusinessName: "",
			wantID: "", wantName: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveAgentRequirementBusiness(tc.businessID, tc.businessName, tc.leadBusinessID, tc.leadBusinessName)
			if got.ID != tc.wantID || got.Name != tc.wantName {
				t.Fatalf("got=%+v want id=%s name=%s", got, tc.wantID, tc.wantName)
			}
		})
	}
}

func TestDirectRequirementContextBaseReturnsLightweightSummaryAndPhases(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)SELECT r\.id, r\.requirement_no, r\.title, coalesce\(r\.description, ''\) AS description,.*coalesce\(r\.business_id::text, ''\) AS business_id,.*coalesce\(br\.name, ''\) AS business_name,.*coalesce\(r\.lead_business_id::text, ''\) AS lead_business_id,.*coalesce\(lb\.name, ''\) AS lead_business_name,.*FROM requirements AS r.*LEFT JOIN projects p.*LEFT JOIN spaces s.*LEFT JOIN business br.*LEFT JOIN business lb.*LEFT JOIN users uc.*LEFT JOIN users upm.*WHERE r\.id = \$1 AND r\.deleted_at IS NULL.*`).
		WithArgs("req-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_no", "title", "description", "summary", "priority", "status", "current_phase_code", "project_id", "project_name", "space_id", "space_name", "business_id", "business_name", "lead_business_id", "lead_business_name", "owner_user_id", "expected_go_live", "creator_id", "creator_name", "updated_at"}).
			AddRow("req-1", "REQ-1", "需求标题", "需求正文", "日报进展摘要", "P1", "ACTIVE", "DESIGN", "project-1", "项目A", "space-1", "研发空间", "business-1", "平台业务线", "lead-business-1", "主导业务线", "user-pm", time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC), "user-creator", "创建人", time.Date(2026, 8, 3, 8, 0, 0, 123000000, time.UTC)))
	mock.ExpectQuery(`(?is)SELECT rp\.id, rp\.phase_code, rp\.phase_name, rp\.status, rp\.progress_percent FROM requirement_phases AS rp WHERE rp\.requirement_id = \$1 AND rp\.deleted_at IS NULL ORDER BY rp\.phase_order asc, rp\.id asc`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "phase_code", "phase_name", "status", "progress_percent"}).
			AddRow("phase-1", "DESIGN", "设计", "ACTIVE", 0.5))
	mock.ExpectQuery(`(?is)SELECT rn\.id, rn\.requirement_phase_id, rn\.node_code, rn\.title, rn\.status, rn\.skip_task_generation, \(rn\.default_task_rules IS NOT NULL AND rn\.default_task_rules <> 'null'::jsonb\) AS has_task_rules, COALESCE\(ro\.role_key, ''\) AS role_key FROM requirement_nodes AS rn LEFT JOIN roles ro ON ro\.id = rn\.role_id WHERE rn\.requirement_id = \$1 AND rn\.deleted_at IS NULL.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_phase_id", "node_code", "title", "status", "skip_task_generation", "role_key"}).
			AddRow("node-1", "phase-1", "D1", "方案设计", "active", false, "FE"))
	expectRequirementActiveRoleKeysLookup(mock, "req-1")

	result, used, err := logicSvc.directRequirementContextBase("req-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Requirement.Summary != "日报进展摘要" {
		t.Fatalf("summary=%q", result.Requirement.Summary)
	}
	if !used {
		t.Fatal("expected direct requirement context base path")
	}
	if result.Requirement.ID != "req-1" || result.Requirement.Project.Name != "项目A" || result.Requirement.Creator.Name != "创建人" {
		t.Fatalf("requirement=%+v", result.Requirement)
	}
	// T49（BUG-1774）：主导业务线有值时，Business 字段必须取主导而不是发起。
	if result.Requirement.Business.ID != "lead-business-1" || result.Requirement.Business.Name != "主导业务线" {
		t.Fatalf("requirement business=%+v", result.Requirement.Business)
	}
	if result.Requirement.ExpectedGoLive != "2026-08-20" || result.Requirement.Version != "2026-08-03T08:00:00.123Z" {
		t.Fatalf("requirement=%+v", result.Requirement)
	}
	if len(result.Phases) != 1 || result.Phases[0].Code != "DESIGN" || result.Phases[0].Status != "active" || len(result.Phases[0].Cards) != 1 {
		t.Fatalf("phases=%+v", result.Phases)
	}
	if result.Phases[0].Cards[0].ID != "node-1" || result.Phases[0].Cards[0].Code != "D1" || result.Phases[0].Cards[0].Status != "active" {
		t.Fatalf("cards=%+v", result.Phases[0].Cards)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 回归：agent 直连快路径必须按卡片实际状态派生 phases[].status，不能直吐
// requirement_phases.status 那个死字段。库里给的是"阶段一 ACTIVE、阶段二 PENDING"
// （建需求时写死的初始值），而卡片显示阶段一已完工、阶段二才是当前——正确响应应当是
// 阶段一 done、阶段二 active，否则模型会把卡点算到早已越过的节点上。
func TestDirectRequirementContextBaseDerivesPhaseStatusFromCards(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)SELECT r\.id, r\.requirement_no, r\.title, coalesce\(r\.description, ''\) AS description,.*FROM requirements AS r.*WHERE r\.id = \$1 AND r\.deleted_at IS NULL.*`).
		WithArgs("req-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_no", "title", "description", "priority", "status", "current_phase_code", "project_id", "project_name", "space_id", "space_name", "business_id", "business_name", "lead_business_id", "lead_business_name", "owner_user_id", "expected_go_live", "creator_id", "creator_name", "updated_at"}).
			AddRow("req-1", "REQ-1", "需求标题", "需求摘要", "P1", "ACTIVE", "BUILD", "project-1", "项目A", "space-1", "研发空间", "business-1", "平台业务线", "lead-business-1", "主导业务线", "user-pm", time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC), "user-creator", "创建人", time.Date(2026, 8, 3, 8, 0, 0, 123000000, time.UTC)))
	mock.ExpectQuery(`(?is)SELECT rp\.id, rp\.phase_code, rp\.phase_name, rp\.status, rp\.progress_percent FROM requirement_phases AS rp WHERE rp\.requirement_id = \$1 AND rp\.deleted_at IS NULL ORDER BY rp\.phase_order asc, rp\.id asc`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "phase_code", "phase_name", "status", "progress_percent"}).
			AddRow("phase-1", "DESIGN", "设计", "ACTIVE", 0).
			AddRow("phase-2", "BUILD", "实施", "PENDING", 0))
	mock.ExpectQuery(`(?is)SELECT rn\.id, rn\.requirement_phase_id, rn\.node_code, rn\.title, rn\.status, rn\.skip_task_generation, \(rn\.default_task_rules IS NOT NULL AND rn\.default_task_rules <> 'null'::jsonb\) AS has_task_rules, COALESCE\(ro\.role_key, ''\) AS role_key FROM requirement_nodes AS rn LEFT JOIN roles ro ON ro\.id = rn\.role_id WHERE rn\.requirement_id = \$1 AND rn\.deleted_at IS NULL.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_phase_id", "node_code", "title", "status", "skip_task_generation", "role_key"}).
			AddRow("node-1", "phase-1", "D1", "方案设计", "done", false, "FE").
			AddRow("node-2", "phase-2", "V1", "技术架构预研", "active", false, "FE").
			AddRow("node-3", "phase-2", "V3", "代码实现与审查", "pending", false, "FE"))
	expectRequirementActiveRoleKeysLookup(mock, "req-1")

	result, used, err := logicSvc.directRequirementContextBase("req-1")
	if err != nil {
		t.Fatal(err)
	}
	if !used {
		t.Fatal("expected direct requirement context base path")
	}
	if len(result.Phases) != 2 {
		t.Fatalf("phases=%+v", result.Phases)
	}
	if result.Phases[0].Status != "done" {
		t.Fatalf("卡片全部完成的阶段应派生为 done，实际 %q（死字段回归）", result.Phases[0].Status)
	}
	if result.Phases[1].Status != "active" {
		t.Fatalf("第一个未完成阶段应派生为 active，实际 %q（死字段回归）", result.Phases[1].Status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// expectRequirementActiveRoleKeysLookup 铺一次"活跃角色集合"的两次查询。
// 这里都返回空，等价于"算不出活跃角色"→ 退化成不过滤，正好用来验证过滤缺省不改变原有行为。
// 过滤本身的行为由 requirement_flow_visibility_test.go 覆盖。
func expectRequirementActiveRoleKeysLookup(mock sqlmock.Sqlmock, requirementID string) {
	mock.ExpectQuery(`(?is)SELECT COALESCE\(extra::text, ''\) FROM "requirements" WHERE id = \$1 AND deleted_at IS NULL.*`).
		WithArgs(requirementID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(""))
	mock.ExpectQuery(`(?is)SELECT DISTINCT ro\.role_key AS role_key FROM requirement_participants AS rp JOIN roles ro ON ro\.id = rp\.role_id.*`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"role_key"}))
}
