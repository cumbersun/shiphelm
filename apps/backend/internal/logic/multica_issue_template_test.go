package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type multicaIssueUsersModel struct {
	model.UsersModel
	user  *model.Users
	users []*model.Users
	err   error
}

func (m *multicaIssueUsersModel) FindOne(_ context.Context, _ string) (*model.Users, error) {
	return m.user, m.err
}

func (m *multicaIssueUsersModel) FindByIDs(_ context.Context, _ []string) ([]*model.Users, error) {
	return m.users, m.err
}

func TestBuildMulticaIssueDescriptionBuildsCodriveHandoff(t *testing.T) {
	ctx := multicaIssueTemplateContext{
		RequirementID:          "requirement-1",
		RequirementNo:          "REQ-1490",
		RequirementTitle:       "Codrive 对接 Multica",
		RequirementDescription: "支持从需求测试节点创建 Multica Issue。",
		LeadBusinessID:         "business-1",
		LeadBusinessName:       "研发平台",
		NodeID:                 "node-test",
		NodeTitle:              "需求测试",
		NodeDescription:        "验证需求功能并沉淀测试结论。",
		WorkItemID:             "work-item-1",
		WorkItemTitle:          "完成 REQ-1490 需求测试",
		WorkItemDescription:    "覆盖创建、跳转和状态回写链路。",
		WorkItemAssigneeID:     "user-1",
		WorkItemAssigneeName:   "张三",
		CurrentArtifacts: []multicaIssueArtifactRef{
			{Title: "当前节点已有用例", Address: "https://codrive.test/api/requirements/requirement-1/artifacts/case-1/content"},
		},
		Predecessors: []multicaIssuePredecessor{
			{
				NodeID:       "node-design",
				NodeTitle:    "需求方案设计",
				Description:  "明确交互和业务规则。",
				Status:       "done",
				AssigneeID:   "user-2",
				AssigneeName: "李四",
				Artifacts: []multicaIssueArtifactRef{
					{Title: "PRD V2.1", Address: "/api/requirements/requirement-1/artifacts/prd-1/content"},
				},
			},
			{NodeID: "node-development", NodeTitle: "需求开发", Status: "done"},
		},
	}

	description := buildMulticaIssueDescription(ctx)
	for _, want := range []string{
		"# Codrive 上下文",
		"当前 Issue 的任务上下文来自 Codrive",
		"## 当前节点与任务",
		"需求测试",
		"验证需求功能并沉淀测试结论",
		"完成 REQ-1490 需求测试",
		"覆盖创建、跳转和状态回写链路",
		"任务经办人：张三（ID：`user-1`）",
		"主导业务线：研发平台（ID：`business-1`）",
		"## 当前节点产物",
		"当前节点已有用例",
		"https://codrive.test/api/requirements/requirement-1/artifacts/case-1/content",
		"## 需求信息",
		"REQ-1490",
		"Codrive 对接 Multica",
		"支持从需求测试节点创建 Multica Issue",
		"## 前置节点与相关产物",
		"需求方案设计",
		"节点经办人：李四（ID：`user-2`）",
		"需求开发",
		"节点经办人：未分配（ID：暂无）",
		"PRD V2.1",
		"/api/requirements/requirement-1/artifacts/prd-1/content",
		"可通过 aicp-mcp 查询 Codrive 中的最新上下文和产物详情",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("description missing %q:\n%s", want, description)
		}
	}

	for _, unwanted := range []string{
		"codrive.requirement_test.context.get",
		"codrive.document.read",
		"work_item_id\":",
		"调用 `",
		"case_mode",
		"API / Page / DB",
	} {
		if strings.Contains(description, unwanted) {
			t.Errorf("description must not contain MCP usage or legacy instructions %q:\n%s", unwanted, description)
		}
	}
}

func TestBuildMulticaIssueDescriptionHandlesUnassignedWorkItem(t *testing.T) {
	description := buildMulticaIssueDescription(multicaIssueTemplateContext{
		WorkItemID:    "work-item-1",
		WorkItemTitle: "需求测试",
	})

	if !strings.Contains(description, "任务经办人：未分配（ID：暂无）") {
		t.Fatalf("description should identify an unassigned work item:\n%s", description)
	}
}

func TestLoadMulticaIssueAssigneeResolvesNameAndID(t *testing.T) {
	users := &multicaIssueUsersModel{user: &model.Users{Id: "user-1", Username: " 张三 "}}
	wi := &model.WorkItems{AssigneeUserId: sql.NullString{String: " user-1 ", Valid: true}}

	id, name, err := loadMulticaIssueAssignee(context.Background(), users, wi)
	if err != nil {
		t.Fatal(err)
	}
	if id != "user-1" || name != "张三" {
		t.Fatalf("assignee=(%q, %q)", id, name)
	}
}

func TestLoadMulticaIssueAssigneePropagatesLookupFailure(t *testing.T) {
	lookupErr := errors.New("lookup failed")
	wi := &model.WorkItems{AssigneeUserId: sql.NullString{String: "user-1", Valid: true}}

	_, _, err := loadMulticaIssueAssignee(context.Background(), &multicaIssueUsersModel{err: lookupErr}, wi)
	if !errors.Is(err, lookupErr) {
		t.Fatalf("error=%v, want lookup failure", err)
	}
}

func TestLoadMulticaPredecessorAssigneesResolvesEachNode(t *testing.T) {
	nodes := []*model.RequirementNodes{
		{Id: "node-1", AssigneeUserId: sql.NullString{String: "user-1", Valid: true}},
		{Id: "node-2", AssigneeUserId: sql.NullString{String: "user-2", Valid: true}},
		{Id: "node-3"},
	}
	users := &multicaIssueUsersModel{users: []*model.Users{
		{Id: "user-1", Username: "张三"},
		{Id: "user-2", Username: "李四"},
	}}

	got, err := loadMulticaPredecessorAssignees(context.Background(), users, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if got["node-1"] != (multicaIssueAssignee{ID: "user-1", Name: "张三"}) || got["node-2"] != (multicaIssueAssignee{ID: "user-2", Name: "李四"}) {
		t.Fatalf("assignees=%#v", got)
	}
	if _, exists := got["node-3"]; exists {
		t.Fatalf("unassigned node should not have an assignee entry: %#v", got)
	}
}

func TestLoadMulticaLeadBusinessResolvesNameAndID(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "name" FROM "business" WHERE id = $1 AND deleted_at IS NULL LIMIT $2`)).
		WithArgs("business-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("研发平台"))

	id, name, err := loadMulticaLeadBusiness(context.Background(), db, &model.Requirements{
		LeadBusinessId: sql.NullString{String: "business-1", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "business-1" || name != "研发平台" {
		t.Fatalf("lead business=(%q, %q)", id, name)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBuildMulticaIssueDescriptionHandlesMissingPredecessors(t *testing.T) {
	description := buildMulticaIssueDescription(multicaIssueTemplateContext{
		RequirementID:    "requirement-1",
		RequirementNo:    "REQ-1490",
		RequirementTitle: "Codrive 对接 Multica",
		NodeID:           "node-test",
		NodeTitle:        "需求测试",
		WorkItemID:       "work-item-1",
		WorkItemTitle:    "需求测试",
	})

	if !strings.Contains(description, "暂无前置节点") {
		t.Fatalf("description should explain that there are no predecessors:\n%s", description)
	}
	if strings.Contains(description, "unknown") {
		t.Fatalf("description should use readable empty-state text instead of unknown:\n%s", description)
	}
}

func TestSelectMulticaIssuePredecessorsUsesLifecycleOrder(t *testing.T) {
	phases := []*model.RequirementPhases{
		{Id: "phase-design", PhaseOrder: 1},
		{Id: "phase-delivery", PhaseOrder: 2},
		{Id: "phase-release", PhaseOrder: 3},
	}
	current := &model.RequirementNodes{Id: "node-test", RequirementPhaseId: "phase-delivery", SortOrder: 20}
	nodes := []*model.RequirementNodes{
		{Id: "node-prd", RequirementPhaseId: "phase-design", Title: "需求方案", SortOrder: 10},
		{Id: "node-dev", RequirementPhaseId: "phase-delivery", Title: "需求开发", SortOrder: 10},
		current,
		{Id: "node-release", RequirementPhaseId: "phase-release", Title: "发布", SortOrder: 10},
	}

	got := selectMulticaIssuePredecessors(current, phases, nodes)
	if len(got) != 2 || got[0].Id != "node-prd" || got[1].Id != "node-dev" {
		t.Fatalf("predecessors=%v", nodeIDs(got))
	}
}

func TestCollectMulticaIssueArtifactsGroupsAbsoluteStableAddressesByNodeCode(t *testing.T) {
	documents := types.LifecycleRequirementDocuments{
		{
			Cards: []types.LifecycleRequirementDocumentCard{
				{
					CardID: "requirement_design",
					Title:  "需求方案设计",
					Files: []types.LifecycleDocumentOutput{
						{Name: "PRD", ArtifactID: "artifact/prd", SourceURL: "https://signed.example/temporary-prd"},
						{Name: "外部文档", SourceURL: "https://docs.example/prd"},
						{Name: "设计链接", ArtifactID: "artifact/link", ArtifactKind: types.ArtifactKindLink, SourceURL: "https://docs.example/design?view=original#section"},
						{Name: "无地址文档"},
					},
				},
			},
		},
	}

	got := collectMulticaIssueArtifactsByNodeCode("https://codrive.test/", "requirement 1", documents)
	refs := got["requirement_design"]
	if len(refs) != 3 {
		t.Fatalf("artifacts=%#v", refs)
	}
	if refs[0].Address != "https://codrive.test/api/requirements/requirement%201/artifacts/artifact%2Fprd/content" {
		t.Fatalf("artifact address=%q", refs[0].Address)
	}
	if refs[1].Address != "https://docs.example/prd" {
		t.Fatalf("source address=%q", refs[1].Address)
	}
	if refs[2].Address != "https://docs.example/design?view=original#section" {
		t.Fatalf("link address=%q", refs[2].Address)
	}
	description := buildMulticaIssueDescription(multicaIssueTemplateContext{CurrentArtifacts: refs})
	if !strings.Contains(description, "[设计链接](https://docs.example/design?view=original#section)") {
		t.Fatalf("description did not preserve link artifact address:\n%s", description)
	}
}

func TestMulticaArtifactAddressFallsBackToRelativePathWithoutConfiguredHost(t *testing.T) {
	got := multicaMCPArtifactAddress("", "requirement 1", "artifact/prd")
	want := "/api/requirements/requirement%201/artifacts/artifact%2Fprd/content"
	if got != want {
		t.Fatalf("artifact address=%q want=%q", got, want)
	}
}

func TestBuildMulticaIssueRequestUsesTemplatedDescription(t *testing.T) {
	request := buildMulticaIssueRequest(multicaIssueRequestInput{
		WorkspaceID:   "workspace-1",
		WorkspaceSlug: "quality",
		Status:        MulticaIssueBacklog,
		AgentID:       "agent-1",
		WorkItemID:    "work-item-1",
		WorkItemTitle: "需求测试",
		Template: multicaIssueTemplateContext{
			RequirementID:    "requirement-1",
			RequirementNo:    "REQ-1490",
			RequirementTitle: "Codrive 对接 Multica",
			NodeID:           "node-test",
			WorkItemID:       "work-item-1",
			WorkItemTitle:    "需求测试",
		},
	})

	if request.Description == "Codrive work item: work-item-1" {
		t.Fatal("CreateIssue payload still uses the legacy one-line description")
	}
	if !strings.Contains(request.Description, "# Codrive 上下文") || !strings.Contains(request.Description, "work-item-1") {
		t.Fatalf("unexpected templated description:\n%s", request.Description)
	}
	if request.Title != "[Codrive] 需求测试 - 需求测试 [work-ite]" {
		t.Fatalf("title=%q", request.Title)
	}
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"work_item_id":"work-item-1"`) {
		t.Fatalf("CreateIssue payload missing work_item_id: %s", payload)
	}
	if strings.Contains(string(payload), `"allow_duplicate"`) {
		t.Fatalf("CreateIssue payload must not allow duplicate issues: %s", payload)
	}
}

func TestBuildMulticaIssueRequestSeparatesSameTitleAcrossWorkItems(t *testing.T) {
	first := buildMulticaIssueRequest(multicaIssueRequestInput{
		WorkItemID:    "d6bcf253-46cb-311c-03c8-82653c22ea46",
		WorkItemTitle: "需求测试1",
	})
	second := buildMulticaIssueRequest(multicaIssueRequestInput{
		WorkItemID:    "ccafb557-a2c7-770b-5eeb-5eb33981a7c9",
		WorkItemTitle: "需求测试1",
	})
	firstRetry := buildMulticaIssueRequest(multicaIssueRequestInput{
		WorkItemID:    "d6bcf253-46cb-311c-03c8-82653c22ea46",
		WorkItemTitle: "需求测试1",
	})

	if first.Title != "[Codrive] 需求测试1 - 需求测试 [d6bcf253]" {
		t.Fatalf("first title=%q", first.Title)
	}
	if second.Title != "[Codrive] 需求测试1 - 需求测试 [ccafb557]" {
		t.Fatalf("second title=%q", second.Title)
	}
	if first.Title == second.Title {
		t.Fatal("different work items with the same display title must not collide remotely")
	}
	if firstRetry.Title != first.Title {
		t.Fatalf("same work item retry title=%q, want stable title %q", firstRetry.Title, first.Title)
	}
}

func nodeIDs(nodes []*model.RequirementNodes) []string {
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node != nil {
			ids = append(ids, node.Id)
		}
	}
	return ids
}
