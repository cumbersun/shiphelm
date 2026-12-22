package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

type ruleNodesFake struct {
	model.RequirementNodesModel
	nodes []*model.RequirementNodes
}

func (f ruleNodesFake) FindByRequirement(context.Context, string) ([]*model.RequirementNodes, error) {
	return f.nodes, nil
}
func (f ruleNodesFake) FindOne(context.Context, string) (*model.RequirementNodes, error) {
	return f.nodes[0], nil
}

type ruleRolesFake struct{ model.RolesModel }

func (ruleRolesFake) FindOne(_ context.Context, id string) (*model.Roles, error) {
	if id != "11111111-1111-4111-8111-111111111111" {
		return nil, model.ErrNotFound
	}
	return &model.Roles{Id: id, RoleKey: "PMO"}, nil
}

func TestDefaultRulesRejectUnknownRole(t *testing.T) {
	sc := &svc.ServiceContext{}
	sc.RolesModel = ruleRolesFake{}
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
	node := types.LifecycleTemplateNodeWriteRequest{RoleID: "11111111-1111-4111-8111-111111111111", NodeCode: "review", Title: "外审", Series: "P", SortOrder: 1,
		DefaultTaskRules: json.RawMessage(`[{"ruleKey":"review","title":"外审","roleId":"22222222-2222-4222-8222-222222222222","taskKind":"operation"}]`)}
	if _, err := l.normalizeTemplateNodeWriteRequests([]types.LifecycleTemplateNodeWriteRequest{node}, nil); err == nil {
		t.Fatal("unknown rule role accepted")
	}
}

func (ruleRolesFake) FindOneByRoleKey(context.Context, string) (*model.Roles, error) {
	return &model.Roles{Id: "11111111-1111-4111-8111-111111111111"}, nil
}

type ruleItemsFake struct {
	model.WorkItemsModel
	rows map[string]*model.WorkItems
	fail bool
}

func (f *ruleItemsFake) FindOne(_ context.Context, id string) (*model.WorkItems, error) {
	if x := f.rows[id]; x != nil {
		return x, nil
	}
	return nil, model.ErrNotFound
}
func (f *ruleItemsFake) Insert(_ context.Context, x *model.WorkItems) (sql.Result, error) {
	if f.fail {
		return nil, errors.New("insert failed")
	}
	f.rows[x.Id] = x
	return ruleResult(1), nil
}

type ruleResult int64

func TestDefaultRulesExcludedFromLegacyMigration(t *testing.T) {
	m := &WorkItemMigration{ctx: context.Background(), svcCtx: &svc.ServiceContext{}}
	node := &model.RequirementNodes{RequirementId: "r", DefaultTaskRules: sql.NullString{String: "[]", Valid: true}, AssigneeUserId: sql.NullString{String: "u", Valid: true}}
	if err := m.migrateNode(node, false, &types.MigrationResponse{}); err != nil {
		t.Fatal(err)
	}
}

func (r ruleResult) LastInsertId() (int64, error) { return 0, nil }
func (r ruleResult) RowsAffected() (int64, error) { return int64(r), nil }
func TestDefaultRulesGeneratePerDefinitionAndMember(t *testing.T) {
	role := "11111111-1111-4111-8111-111111111111"
	raw, _ := json.Marshal([]templaterules.Rule{{RuleKey: "a", Title: "外审", RoleID: role, TaskKind: "operation"}, {RuleKey: "b", Title: "排期", RoleID: role, TaskKind: "operation"}})
	node := &model.RequirementNodes{Id: "n", RoleId: role, NodeCode: "review", DefaultTaskRules: sql.NullString{String: string(raw), Valid: true}}
	sc := &svc.ServiceContext{}
	sc.RequirementNodesModel = ruleNodesFake{nodes: []*model.RequirementNodes{node}}
	sc.RolesModel = ruleRolesFake{}
	items := &ruleItemsFake{rows: map[string]*model.WorkItems{}}
	sc.WorkItemsModel = items
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
	members := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PMO", Users: []string{"u1", "u2", "u1"}}}
	made, err := l.autoCreateWorkItems("r", members)
	if err != nil || len(made) != 4 {
		t.Fatal(len(made), err)
	}
	for _, wi := range made {
		if wi.TaskKind.String != "operation" || !wi.SourceTaskRuleKey.Valid {
			t.Fatal(wi)
		}
	}
	made, err = l.autoCreateWorkItems("r", members)
	if err != nil || len(made) != 0 {
		t.Fatal("retry", len(made), err)
	}
	node.SkipTaskGeneration = true
	items.rows = map[string]*model.WorkItems{}
	made, err = l.autoCreateWorkItems("r", members)
	if err != nil || len(made) != 0 {
		t.Fatal("skip", made, err)
	}
	node.SkipTaskGeneration = false
	node.DefaultTaskRules.String = "[]"
	made, err = l.autoCreateWorkItems("r", members)
	if err != nil || len(made) != 0 {
		t.Fatal("empty", made, err)
	}
	node.DefaultTaskRules.String = string(raw)
	items.fail = true
	if _, err = l.autoCreateWorkItems("r", members); err == nil {
		t.Fatal("insert failure swallowed")
	}
}

func TestReviewDefaultRuleCreatesSingleWorkItemForFirstPD(t *testing.T) {
	role := "11111111-1111-4111-8111-111111111111"
	raw, _ := json.Marshal([]templaterules.Rule{
		{RuleKey: "review", Title: "需求外审", RoleID: role, TaskKind: "operation", TaskSubType: "review"},
		{RuleKey: "schedule", Title: "排期", RoleID: role, TaskKind: "operation", TaskSubType: "default"},
	})
	node := &model.RequirementNodes{Id: "n", RoleId: role, NodeCode: "review", DefaultTaskRules: sql.NullString{String: string(raw), Valid: true}}
	sc := &svc.ServiceContext{}
	sc.RequirementNodesModel = ruleNodesFake{nodes: []*model.RequirementNodes{node}}
	sc.RolesModel = ruleRolesFake{}
	items := &ruleItemsFake{rows: map[string]*model.WorkItems{}}
	sc.WorkItemsModel = items
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
	members := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{"pd-1", "pd-2", "pd-1"}}}
	made, err := l.autoCreateWorkItems("r", members)
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 3 {
		t.Fatalf("want 1 review + 2 schedule tasks, got %d", len(made))
	}
	var reviewAssignees []string
	for _, wi := range made {
		if wi.TaskSubType.Valid && wi.TaskSubType.String == "review" {
			reviewAssignees = append(reviewAssignees, wi.AssigneeUserId.String)
		}
	}
	if len(reviewAssignees) != 1 || reviewAssignees[0] != "pd-1" {
		t.Fatalf("review assignees=%v, want single first PD pd-1", reviewAssignees)
	}
}

type unavailableRuleRoles struct{ model.RolesModel }

func (unavailableRuleRoles) FindOneByRoleKey(context.Context, string) (*model.Roles, error) {
	return nil, errors.New("role service unavailable")
}
func TestDefaultRulesRoleFailureIsReturned(t *testing.T) {
	sc := &svc.ServiceContext{}
	sc.RolesModel = unavailableRuleRoles{}
	sc.RequirementNodesModel = ruleNodesFake{nodes: []*model.RequirementNodes{{Id: "n", RoleId: "r", DefaultTaskRules: sql.NullString{String: `[]`, Valid: true}}}}
	sc.WorkItemsModel = &ruleItemsFake{rows: map[string]*model.WorkItems{}}
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
	if _, err := l.autoCreateWorkItems("r", []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{"u"}}}); err == nil {
		t.Fatal("role lookup failure swallowed")
	}
}

func TestNewTemplateSingleNodeAndLegacyCompatibility(t *testing.T) {
	l := &LifecycleAPILogic{svcCtx: &svc.ServiceContext{}}
	nodes := []types.LifecycleTemplateNodeWriteRequest{{RoleID: "role", NodeCode: "a", Title: "A", Series: "P", SortOrder: 1}, {RoleID: "role", NodeCode: "b", Title: "B", Series: "P", SortOrder: 2}}
	phases := []types.LifecycleTemplatePhaseWriteRequest{{PhaseCode: "RESEARCH", PhaseName: "设计", PhaseOrder: 1, Nodes: nodes}}
	if _, err := l.normalizeTemplatePhaseWriteRequests(phases, nil); err == nil {
		t.Fatal("new template accepted two nodes")
	}
	existing := map[string]repo.RequirementTemplateNode{"a": {NodeCode: "a", TemplatePhaseID: "p"}, "b": {NodeCode: "b", TemplatePhaseID: "p"}}
	if _, err := l.normalizeTemplatePhaseWriteRequests(phases, existing); err != nil {
		t.Fatal("legacy phase rejected", err)
	}
}

func TestPreReleaseTemplatePhaseIsAccepted(t *testing.T) {
	l := &LifecycleAPILogic{svcCtx: &svc.ServiceContext{}}
	phases := []types.LifecycleTemplatePhaseWriteRequest{{PhaseCode: "PRE_RELEASE", PhaseName: "预发验证", PhaseOrder: 1}}
	if _, err := l.normalizeTemplatePhaseWriteRequests(phases, nil); err != nil {
		t.Fatalf("PRE_RELEASE phase rejected: %v", err)
	}
}

func TestRegionalAssessmentAndLocalReviewAreIndependentTemplatePhases(t *testing.T) {
	l := &LifecycleAPILogic{svcCtx: &svc.ServiceContext{}}
	phases := []types.LifecycleTemplatePhaseWriteRequest{
		{PhaseCode: "ASSESSMENT", PhaseName: "需求评估", PhaseOrder: 2},
		{PhaseCode: "LOCAL_REVIEW", PhaseName: "本地审核", PhaseOrder: 3},
	}
	if _, err := l.normalizeTemplatePhaseWriteRequests(phases, nil); err != nil {
		t.Fatalf("independent regional phases rejected: %v", err)
	}
}

func TestDefaultRulesPatchOmissionEmptyAndNull(t *testing.T) {
	sc := &svc.ServiceContext{}
	sc.RolesModel = ruleRolesFake{}
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
	raw := `[{"ruleKey":"stable","title":"外审","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation"}]`
	existing := map[string]repo.RequirementTemplateNode{"a": {NodeCode: "a", DefaultTaskRules: raw}}
	node := types.LifecycleTemplateNodeWriteRequest{RoleID: "11111111-1111-4111-8111-111111111111", NodeCode: "a", Title: "节点", Series: "P", SortOrder: 1}
	got, err := l.normalizeTemplateNodeWriteRequests([]types.LifecycleTemplateNodeWriteRequest{node}, existing)
	if err != nil || got[0].DefaultTaskRules != raw {
		t.Fatal("omission lost rules", got, err)
	}
	node.DefaultTaskRules = json.RawMessage(`[]`)
	got, err = l.normalizeTemplateNodeWriteRequests([]types.LifecycleTemplateNodeWriteRequest{node}, existing)
	if err != nil || got[0].DefaultTaskRules != "[]" {
		t.Fatal("clear failed", got, err)
	}
	node.DefaultTaskRules = json.RawMessage(` null `)
	if _, err = l.normalizeTemplateNodeWriteRequests([]types.LifecycleTemplateNodeWriteRequest{node}, existing); err == nil {
		t.Fatal("null downgrade accepted")
	}
}
