package logic

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type replacementTaskPhases struct {
	model.RequirementPhasesModel
	rows map[string][]*model.RequirementPhases
}

func (m *replacementTaskPhases) FindByRequirement(_ context.Context, id string) ([]*model.RequirementPhases, error) {
	return m.rows[id], nil
}
func (m *replacementTaskPhases) Insert(_ context.Context, row *model.RequirementPhases) (sql.Result, error) {
	m.rows[row.RequirementId] = append(m.rows[row.RequirementId], row)
	return ruleResult(1), nil
}

type replacementTaskNodes struct {
	model.RequirementNodesModel
	rows map[string][]*model.RequirementNodes
}

func (m *replacementTaskNodes) FindByPhases(_ context.Context, phaseIDs []string) ([]*model.RequirementNodes, error) {
	var nodes []*model.RequirementNodes
	for _, phaseID := range phaseIDs {
		for _, group := range m.rows {
			for _, node := range group {
				if node.RequirementPhaseId == phaseID {
					nodes = append(nodes, node)
				}
			}
		}
	}
	return nodes, nil
}
func (m *replacementTaskNodes) FindByRequirement(_ context.Context, id string) ([]*model.RequirementNodes, error) {
	return m.rows[id], nil
}
func (m *replacementTaskNodes) FindByPhase(_ context.Context, phaseID string) ([]*model.RequirementNodes, error) {
	var nodes []*model.RequirementNodes
	for _, group := range m.rows {
		for _, node := range group {
			if node.RequirementPhaseId == phaseID {
				nodes = append(nodes, node)
			}
		}
	}
	return nodes, nil
}
func (m *replacementTaskNodes) FindOne(_ context.Context, id string) (*model.RequirementNodes, error) {
	for _, group := range m.rows {
		for _, node := range group {
			if node.Id == id {
				return node, nil
			}
		}
	}
	return nil, model.ErrNotFound
}
func (m *replacementTaskNodes) Insert(_ context.Context, row *model.RequirementNodes) (sql.Result, error) {
	m.rows[row.RequirementId] = append(m.rows[row.RequirementId], row)
	return ruleResult(1), nil
}

type replacementTaskRoles struct{ model.RolesModel }

const replacementPDRoleID = "11111111-1111-4111-8111-111111111111"
const replacementQCRoleID = "22222222-2222-4222-8222-222222222222"

func (replacementTaskRoles) FindOneByRoleKey(_ context.Context, key string) (*model.Roles, error) {
	if key == "PD" {
		return &model.Roles{Id: replacementPDRoleID, RoleKey: key}, nil
	}
	if key == "QC" {
		return &model.Roles{Id: replacementQCRoleID, RoleKey: key}, nil
	}
	return nil, model.ErrNotFound
}
func (replacementTaskRoles) FindOne(_ context.Context, id string) (*model.Roles, error) {
	if id == replacementPDRoleID {
		return &model.Roles{Id: id, RoleKey: "PD"}, nil
	}
	if id == replacementQCRoleID {
		return &model.Roles{Id: id, RoleKey: "QC"}, nil
	}
	return nil, model.ErrNotFound
}

type replacementTaskItems struct {
	model.WorkItemsModel
	rows []*model.WorkItems
}

func (m *replacementTaskItems) FindOne(_ context.Context, id string) (*model.WorkItems, error) {
	for _, row := range m.rows {
		if row.Id == id {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}
func (m *replacementTaskItems) FindReviewBySource(_ context.Context, sourceID string) (*model.WorkItems, error) {
	for _, row := range m.rows {
		if row.SourceWorkItemId.Valid && row.SourceWorkItemId.String == sourceID {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}
func (m *replacementTaskItems) Insert(_ context.Context, row *model.WorkItems) (sql.Result, error) {
	m.rows = append(m.rows, row)
	return ruleResult(1), nil
}
func (m *replacementTaskItems) FindByRequirementIDs(_ context.Context, requirementIDs []string) ([]*model.WorkItems, error) {
	wanted := make(map[string]struct{}, len(requirementIDs))
	for _, id := range requirementIDs {
		wanted[id] = struct{}{}
	}
	var out []*model.WorkItems
	for _, row := range m.rows {
		if row != nil {
			if _, ok := wanted[row.RequirementId]; ok {
				out = append(out, row)
			}
		}
	}
	return out, nil
}

func TestTerminateAndCreateRegeneratesRuleTasksAndQualityReview(t *testing.T) {
	const actor = "actor-1"
	extra, err := writeExtraBucket(nil, lifecycleRequirementExtra{
		CreatorID: actor,
		Members:   []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{actor}}},
		Cards: map[string]types.LifecycleCardState{
			"start_1":    {Status: types.LifecycleCardStatusDone},
			"research_1": {Status: types.LifecycleCardStatusDone},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	requirements := &replacementRequirementsModel{rows: map[string]*model.Requirements{
		"old": {Id: "old", Title: "Old", Status: "ACTIVE", CreatedBy: nullableStringFromRaw(actor), Extra: extra},
	}}
	phases := &replacementTaskPhases{rows: map[string][]*model.RequirementPhases{
		"old": {
			{Id: "phase-start", RequirementId: "old", PhaseCode: "START", PhaseName: "启动", PhaseOrder: 1},
			{Id: "phase-old", RequirementId: "old", PhaseCode: "RESEARCH", PhaseName: "设计", PhaseOrder: 2},
		},
	}}
	nodes := &replacementTaskNodes{rows: map[string][]*model.RequirementNodes{
		"old": {
			{Id: "node-start", RequirementId: "old", RequirementPhaseId: "phase-start", RoleId: replacementPDRoleID, NodeCode: "start_1", Title: "新建", Status: "done", SkipTaskGeneration: true, Extra: "{}"},
			{Id: "node-old", RequirementId: "old", RequirementPhaseId: "phase-old", RoleId: replacementPDRoleID, NodeCode: "research_1", Title: "需求设计", Status: "done", DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"design","title":"方案设计","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery"}]`, Valid: true}, Extra: "{}"},
		},
	}}
	items := &replacementTaskItems{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements, RequirementPhasesModel: phases, RequirementNodesModel: nodes,
		WorkItemsModel: items, RolesModel: replacementTaskRoles{}, UsersModel: &replacementUsersModel{},
	}}
	_, newID, _, err := NewTerminateAndCreateLogic(ctx, service).TerminateAndCreate("old", "replace")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes.rows[newID]) != 2 || !nodes.rows[newID][0].SkipTaskGeneration || nodes.rows[newID][0].Status != "done" ||
		!nodes.rows[newID][0].CompletedAt.Valid || !nodes.rows[newID][1].DefaultTaskRules.Valid {
		t.Fatalf("replacement node lost task rules: %+v", nodes.rows[newID])
	}
	var replacementExtra lifecycleRequirementExtra
	if _, err := parseExtraBucket(requirements.rows[newID].Extra, &replacementExtra); err != nil {
		t.Fatal(err)
	}
	if replacementExtra.Cards["start_1"].Status != types.LifecycleCardStatusDone {
		t.Fatalf("replacement start card was not completed: %+v", replacementExtra.Cards["start_1"])
	}
	if len(items.rows) != 2 || items.rows[0].Title != "方案设计" || items.rows[0].TaskKind.String != "delivery" ||
		items.rows[0].RequirementId != newID || items.rows[1].SourceWorkItemId.String != items.rows[0].Id {
		t.Fatalf("replacement tasks=%+v", items.rows)
	}
}

func TestRuleTemplateNodeVisibilityFollowsEnabledRoles(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT .*FROM "requirements"`).WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(`{"lifecycle":{"enabledRoleKeys":["QC"]}}`))
	mock.ExpectQuery(`SELECT .*FROM requirement_participants`).WillReturnRows(sqlmock.NewRows([]string{"role_key"}))
	service := &svc.ServiceContext{DefaultDB: gormDB, ModelStores: svc.ModelStores{
		RequirementPhasesModel: &replacementTaskPhases{rows: map[string][]*model.RequirementPhases{
			"req": {{Id: "phase", RequirementId: "req", PhaseCode: "RESEARCH", PhaseName: "设计", PhaseOrder: 1}},
		}},
		RequirementNodesModel: &replacementTaskNodes{rows: map[string][]*model.RequirementNodes{
			"req": {
				{Id: "node", RequirementId: "req", RequirementPhaseId: "phase", RoleId: replacementPDRoleID, NodeCode: "research_1", Title: "需求设计", Status: "pending", DefaultTaskRules: sql.NullString{String: `[]`, Valid: true}, InputContext: "{}", OutputSummary: "{}", Extra: "{}"},
				{Id: "node-2", RequirementId: "req", RequirementPhaseId: "phase", RoleId: replacementPDRoleID, NodeCode: "review_1", Title: "验收", Status: "pending", DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"qc","title":"QC验收","roleId":"22222222-2222-4222-8222-222222222222","taskKind":"operation"}]`, Valid: true}, InputContext: "{}", OutputSummary: "{}", Extra: "{}"},
			},
		}},
		RolesModel: replacementTaskRoles{},
	}}
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: service}
	_, phases, _, err := l.loadRequirementPhaseBundleFromDB("req", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(phases) != 1 || len(phases[0].Cards) != 2 || phases[0].Cards[0].Visible || !phases[0].Cards[1].Visible {
		t.Fatalf("rule node visibility must follow owner or task role: %+v", phases)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRuleTemplateNodeUnskipsForTaskRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT id,node_code,status,role_id,default_task_rules,skip_task_generation`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "status", "role_id", "default_task_rules", "skip_task_generation"}).
			AddRow("node", "test_1", "skipped", replacementPDRoleID, `[{"ruleKey":"qc","title":"QC验收","roleId":"22222222-2222-4222-8222-222222222222","taskKind":"operation"}]`, false))
	mock.ExpectQuery(`SELECT id, role_key FROM "roles"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "role_key"}).AddRow(replacementPDRoleID, "PD").AddRow(replacementQCRoleID, "QC"))
	mock.ExpectExec(`UPDATE requirement_nodes SET status =`).WillReturnResult(sqlmock.NewResult(0, 1))
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: gormDB}}
	l.syncRuleNodeStatusByEnabledRoles("req", []string{"QC"}, nil)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRuleTemplateNodeSkipsWithoutRelatedRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT id,node_code,status,role_id,default_task_rules,skip_task_generation`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "status", "role_id", "default_task_rules", "skip_task_generation"}).
			AddRow("node", "test_1", "pending", replacementPDRoleID, `[{"ruleKey":"qc","title":"QC验收","roleId":"22222222-2222-4222-8222-222222222222","taskKind":"operation"}]`, false))
	mock.ExpectQuery(`SELECT id, role_key FROM "roles"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "role_key"}).AddRow(replacementPDRoleID, "PD").AddRow(replacementQCRoleID, "QC"))
	for _, table := range []string{"task_artifacts", "requirement_assets", "work_items"} {
		mock.ExpectQuery(`SELECT count\(\*\) FROM "` + table + `"`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	}
	mock.ExpectExec(`UPDATE requirement_nodes SET status =`).WillReturnResult(sqlmock.NewResult(0, 1))
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: gormDB}}
	l.syncRuleNodeStatusByEnabledRoles("req", []string{"DEV"}, nil)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
