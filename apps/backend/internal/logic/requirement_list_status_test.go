package logic

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestRequirementListIncludesSites(t *testing.T) {
	row := &model.Requirements{Id: "r", Status: "IN_PROGRESS", InfoReviewSites: []string{"AU", "MAIN"}}
	got := (&BatchAPILogic{}).assembleRequirementList(row, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if len(got.InfoReviewSites) != 2 || got.InfoReviewSites[0] != "AU" || got.InfoReviewSites[1] != "MAIN" {
		t.Fatalf("infoReviewSites = %#v", got.InfoReviewSites)
	}
}

func TestRequirementListStatusAliases(t *testing.T) {
	for old, want := range map[string]string{"线上验收": "发布中", "需求发布": "发布中", "需求验收": "测试中", "UI设计": "设计中", "需求测试": "测试中", "预发测试中": "预发测试中", "需求新建": "新建"} {
		t.Run(old, func(t *testing.T) {
			row := &model.Requirements{Id: "r", Status: "IN_PROGRESS", TemplateId: sql.NullString{String: "t", Valid: true}, CurrentVisibleNodeId: sql.NullString{String: "n", Valid: true}}
			node := &model.RequirementNodes{Id: "n", NodeCode: "code", Title: old}
			got := (&BatchAPILogic{}).assembleRequirementList(row, nil, nil, nil, nil, nil, nil, nil, map[string]map[string]string{"t": {"code": old}}, map[string]*model.RequirementNodes{"n": node})
			if got.StatusText != want || got.CurrentVisibleNodeStatusText != want {
				t.Fatalf("list statusText=%q currentVisibleNodeStatusText=%q want=%q", got.StatusText, got.CurrentVisibleNodeStatusText, want)
			}
		})
	}
}

func TestHistoricalNewNodeUsesNewDisplayLabel(t *testing.T) {
	for _, tc := range []struct {
		name               string
		title              string
		templateStatusText string
	}{
		{name: "historical_new_node", title: "需求新建", templateStatusText: "需求新建"},
		{name: "new_node", title: "新建", templateStatusText: "新建"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			phase := &model.RequirementPhases{Id: "p", PhaseCode: "START", PhaseName: "阶段一"}
			node := &model.RequirementNodes{Id: "n", NodeCode: "start_1", Title: tc.title, Extra: "{}"}
			card, err := requirementNodeToLifecycleCard(node, phase, nil, map[string]string{"start_1": tc.templateStatusText})
			if err != nil {
				t.Fatal(err)
			}
			if card.Title != "新建" || card.TemplateStatusText != "新建" {
				t.Fatalf("node display title=%q templateStatusText=%q, want 新建", card.Title, card.TemplateStatusText)
			}
			row := &model.Requirements{Id: "r", CurrentVisibleNodeId: sql.NullString{String: "n", Valid: true}}
			phases := []types.LifecyclePhase{{Cards: []types.LifecyclePhaseCard{lifecyclePhaseCardFromState(node.NodeCode, card)}}}
			if got := resolveCurrentNodeText(row, phases); got != "新建" {
				t.Fatalf("resolveCurrentNodeText() = %q, want 新建", got)
			}
		})
	}

	t.Run("batch_list_item_normalizes_historical_new_node", func(t *testing.T) {
		row := &model.Requirements{
			Id:                   "r",
			TemplateId:           sql.NullString{String: "t", Valid: true},
			CurrentVisibleNodeId: sql.NullString{String: "n", Valid: true},
		}
		batch := &lifecycleRequirementBatchData{
			phasesByRequirement:  map[string][]*model.RequirementPhases{"r": {{Id: "p", PhaseCode: "START", PhaseName: "阶段一"}}},
			nodesByPhase:         map[string][]*model.RequirementNodes{"p": {{Id: "n", NodeCode: "start_1", Title: "需求新建", Extra: "{}"}}},
			statusTextByTemplate: map[string]map[string]string{"t": {"start_1": "需求新建"}},
		}
		got, err := (&LifecycleAPILogic{}).buildRequirementListItem(row, batch)
		if err != nil {
			t.Fatal(err)
		}
		if got.CurrentNodeTitle != "新建" || got.CurrentVisibleNodeStatusText != "新建" {
			t.Fatalf("batch item currentNodeTitle=%q statusText=%q, want 新建", got.CurrentNodeTitle, got.CurrentVisibleNodeStatusText)
		}
		card := got.Cards["start_1"]
		if card.Title != "新建" || card.TemplateStatusText != "新建" {
			t.Fatalf("batch card title=%q templateStatusText=%q, want 新建", card.Title, card.TemplateStatusText)
		}
	})

	t.Run("documents_phase_cards_normalize_historical_new_node", func(t *testing.T) {
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementPhasesModel = &displayLabelStubPhasesModel{
			phases: []*model.RequirementPhases{{Id: "p", PhaseCode: "START", PhaseName: "阶段一", PhaseOrder: 1}},
		}
		svcCtx.RequirementNodesModel = &displayLabelStubNodesModel{
			nodesByPhase: map[string][]*model.RequirementNodes{
				"p": {{Id: "n", NodeCode: "start_1", Title: "需求新建", Extra: "{}"}},
			},
		}
		logic := &LifecycleAPILogic{
			ctx:    context.Background(),
			svcCtx: svcCtx,
		}
		docPhases, err := logic.buildRequirementDocumentPhases("r", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(docPhases) != 1 || len(docPhases[0].Cards) != 1 {
			t.Fatalf("unexpected document phases: %#v", docPhases)
		}
		if docPhases[0].Cards[0].Title != "新建" {
			t.Fatalf("document card title=%q, want 新建", docPhases[0].Cards[0].Title)
		}
	})
}

type displayLabelStubPhasesModel struct {
	model.RequirementPhasesModel
	phases []*model.RequirementPhases
}

func (m *displayLabelStubPhasesModel) FindByRequirement(_ context.Context, _ string) ([]*model.RequirementPhases, error) {
	return m.phases, nil
}

type displayLabelStubNodesModel struct {
	model.RequirementNodesModel
	nodesByPhase map[string][]*model.RequirementNodes
}

func (m *displayLabelStubNodesModel) FindByPhase(_ context.Context, phaseID string) ([]*model.RequirementNodes, error) {
	return m.nodesByPhase[phaseID], nil
}

func TestLifecycleListStatusAliases(t *testing.T) {
	row := &model.Requirements{Id: "r", TemplateId: sql.NullString{String: "t", Valid: true}, CurrentVisibleNodeId: sql.NullString{String: "n", Valid: true}}
	batch := &lifecycleRequirementBatchData{phasesByRequirement: map[string][]*model.RequirementPhases{"r": {{Id: "p"}}}, nodesByPhase: map[string][]*model.RequirementNodes{"p": {{Id: "n", NodeCode: "code"}}}, statusTextByTemplate: map[string]map[string]string{"t": {"code": "线上验收"}}}
	got, err := (&LifecycleAPILogic{}).buildRequirementListItem(row, batch)
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentVisibleNodeStatusText != "发布中" {
		t.Fatalf("status=%q", got.CurrentVisibleNodeStatusText)
	}
}

func TestRequirementListTerminalPriority(t *testing.T) {
	for state, want := range map[string]string{"DONE": "已完成", "TERMINATED": "已终止"} {
		row := &model.Requirements{Id: "r", Status: state, TemplateId: sql.NullString{String: "t", Valid: true}, CurrentVisibleNodeId: sql.NullString{String: "n", Valid: true}}
		got := (&BatchAPILogic{}).assembleRequirementList(row, nil, nil, nil, nil, nil, nil, nil, map[string]map[string]string{"t": {"code": "线上验收"}}, map[string]*model.RequirementNodes{"n": {NodeCode: "code"}})
		if got.StatusText != want {
			t.Errorf("%s list=%q want=%q", state, got.StatusText, want)
		}
	}
}
func TestWorkItemBatchRuleFields(t *testing.T) {
	wi := &model.WorkItems{Id: "w", TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "review", Valid: true}, ReviewResult: sql.NullString{String: "failed", Valid: true}, SourceTaskRuleKey: sql.NullString{String: "rule", Valid: true}}
	got := (&BatchAPILogic{}).assembleWorkItemList(wi, nil, nil)
	if got.TaskKind == nil || got.SourceTaskRuleKey == nil || got.ReviewResult == nil || *got.ReviewResult != "failed" {
		t.Fatalf("missing fields: %+v", got)
	}
	wi.TaskKind = sql.NullString{}
	wi.ReviewResult = sql.NullString{}
	wi.SourceTaskRuleKey = sql.NullString{}
	got = (&BatchAPILogic{}).assembleWorkItemList(wi, nil, nil)
	if got.TaskKind != nil || got.SourceTaskRuleKey != nil || got.ReviewResult != nil {
		t.Fatal("manual task inherited rule")
	}
}
func TestRequirementNullStatusDoesNotMapTitle(t *testing.T) {
	row := &model.Requirements{Id: "r", CurrentVisibleNodeId: sql.NullString{String: "n", Valid: true}}
	got := (&BatchAPILogic{}).assembleRequirementList(row, nil, nil, nil, nil, nil, nil, nil, nil, map[string]*model.RequirementNodes{"n": {NodeCode: "code", Title: "UI设计"}})
	if got.StatusText != "UI设计" {
		t.Fatalf("node title changed: %s", got.StatusText)
	}
}
