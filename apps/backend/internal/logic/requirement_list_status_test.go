package logic

import (
	"database/sql"
	"gateai_aicp/apps/backend/internal/model"
	"testing"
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
	node := &model.RequirementNodes{Id: "n", NodeCode: "start_1", Title: "需求新建", Extra: "{}"}
	card, err := requirementNodeToLifecycleCard(node, &model.RequirementPhases{}, nil, map[string]string{"start_1": "需求新建"})
	if err != nil {
		t.Fatal(err)
	}
	if card.Title != "新建" || card.TemplateStatusText != "新建" {
		t.Fatalf("historical node display title=%q templateStatusText=%q", card.Title, card.TemplateStatusText)
	}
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
