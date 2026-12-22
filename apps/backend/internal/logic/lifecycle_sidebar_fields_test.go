package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type sidebarPhases struct{ model.RequirementPhasesModel }

func (sidebarPhases) FindByRequirement(context.Context, string) ([]*model.RequirementPhases, error) {
	return []*model.RequirementPhases{{Id: "review-phase", PhaseCode: "REVIEW"}, {Id: "test-phase", PhaseCode: "TEST"}}, nil
}

type sidebarNodes struct {
	model.RequirementNodesModel
	nodes []*model.RequirementNodes
}

func (m sidebarNodes) FindByPhase(_ context.Context, phaseID string) ([]*model.RequirementNodes, error) {
	var nodes []*model.RequirementNodes
	for _, node := range m.nodes {
		if node.RequirementPhaseId == phaseID {
			nodes = append(nodes, node)
		}
	}
	return nodes, nil
}

type sidebarWorkItems struct {
	model.WorkItemsModel
	items    []*model.WorkItems
	err      error
	requests [][]string
}

func (m *sidebarWorkItems) FindByRequirementIDs(_ context.Context, ids []string) ([]*model.WorkItems, error) {
	m.requests = append(m.requests, ids)
	return m.items, m.err
}

func sidebarNode(id, status string) *model.RequirementNodes {
	return &model.RequirementNodes{Id: id, RequirementPhaseId: "review-phase", NodeCode: id, Status: status, Extra: "{}"}
}

func sidebarTask(node, result string) *model.WorkItems {
	return &model.WorkItems{RequirementId: "req-sidebar", RequirementNodeId: node, WorkItemType: "requirement", Status: "pending",
		TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "review", Valid: true},
		ReviewResult: sql.NullString{String: result, Valid: result != ""}}
}

func sidebarBuilders(l *LifecycleAPILogic) map[string]func(*model.Requirements) (*types.LifecycleRequirement, error) {
	return map[string]func(*model.Requirements) (*types.LifecycleRequirement, error){
		"patch": l.buildRequirementFromDB,
		"get": func(row *model.Requirements) (*types.LifecycleRequirement, error) {
			return l.buildRequirementDetailFromDBWithOptions(row, lifecycleRequirementDetailOptions{includeMembers: false})
		},
	}
}

func sidebarJSON(t *testing.T, req *types.LifecycleRequirement) map[string]any {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err = json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRequirementSidebarConfirmedFieldsContract(t *testing.T) {
	for _, populated := range []bool{false, true} {
		row := &model.Requirements{Id: "req-sidebar"}
		want := map[string]any{"infoReviewRequirementType": nil, "infoReviewComplexity": nil, "infoReviewClientTypes": []any{}, "reviewResult": "unreviewed"}
		if populated {
			row.InfoReviewRequirementType = sql.NullString{String: "平台配置/研发基建/统一化", Valid: true}
			row.InfoReviewComplexity = sql.NullString{String: "L2", Valid: true}
			row.InfoReviewClientTypes = []string{"web", "BE", "legacy"}
			want["infoReviewRequirementType"], want["infoReviewComplexity"] = row.InfoReviewRequirementType.String, "L2"
			want["infoReviewClientTypes"] = []any{"web", "BE", "legacy"}
		}
		l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{}}
		for name, build := range sidebarBuilders(l) {
			t.Run(name+"/"+row.InfoReviewComplexity.String, func(t *testing.T) {
				got, err := build(row)
				if err != nil {
					t.Fatal(err)
				}
				body := sidebarJSON(t, got)
				for key, value := range want {
					actual, present := body[key]
					if !present || !reflect.DeepEqual(actual, value) {
						t.Errorf("%s: got %#v (present=%v), want %#v", key, actual, present, value)
					}
				}
			})
		}
	}
}

func TestRequirementSidebarReviewResultContract(t *testing.T) {
	tests := []struct {
		name  string
		nodes []*model.RequirementNodes
		items []*model.WorkItems
		want  string
	}{
		{"no review node", nil, []*model.WorkItems{sidebarTask("orphan", "failed")}, "unreviewed"},
		{"pending includes saved pass", []*model.RequirementNodes{sidebarNode("r", "pending")}, []*model.WorkItems{sidebarTask("r", "passed")}, "passed"},
		{"pending failure wins", []*model.RequirementNodes{sidebarNode("r", "pending")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "failed")}, "failed"},
		{"pending all unset", []*model.RequirementNodes{sidebarNode("r", "pending")}, []*model.WorkItems{sidebarTask("r", "")}, "unreviewed"},
		{"skipped ignores retained failure", []*model.RequirementNodes{sidebarNode("r", "skipped")}, []*model.WorkItems{sidebarTask("r", "failed")}, "unreviewed"},
		{"active without tasks", []*model.RequirementNodes{sidebarNode("r", "active")}, nil, "unreviewed"},
		{"active all unset", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", "")}, "unreviewed"},
		{"active pass and unset", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "")}, "unreviewed"},
		{"active all passed", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "passed")}, "passed"},
		{"active unset before pass", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", ""), sidebarTask("r", "passed")}, "unreviewed"},
		{"failure wins over unset", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", ""), sidebarTask("r", "failed")}, "failed"},
		{"unknown result cannot pass", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "legacy")}, "unreviewed"},
		{"done with unset", []*model.RequirementNodes{sidebarNode("r", "done")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "")}, "unreviewed"},
		{"done all passed", []*model.RequirementNodes{sidebarNode("r", "done")}, []*model.WorkItems{sidebarTask("r", "passed")}, "passed"},
		{"multiple one node lacks tasks", []*model.RequirementNodes{sidebarNode("r1", "active"), sidebarNode("r2", "active")}, []*model.WorkItems{sidebarTask("r1", "passed")}, "unreviewed"},
		{"multiple all tasks passed", []*model.RequirementNodes{sidebarNode("r1", "done"), sidebarNode("r2", "active")}, []*model.WorkItems{sidebarTask("r1", "passed"), sidebarTask("r2", "passed")}, "passed"},
		{"skipped cannot turn other pass into full pass", []*model.RequirementNodes{sidebarNode("r1", "active"), sidebarNode("r2", "skipped")}, []*model.WorkItems{sidebarTask("r1", "passed"), sidebarTask("r2", "failed")}, "unreviewed"},
		{"active failure wins", []*model.RequirementNodes{sidebarNode("r", "active")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "failed")}, "failed"},
		{"done preserves failure", []*model.RequirementNodes{sidebarNode("r", "done")}, []*model.WorkItems{sidebarTask("r", "failed")}, "failed"},
		{"done without results", []*model.RequirementNodes{sidebarNode("r", "done")}, nil, "unreviewed"},
		{"terminated retains failure", []*model.RequirementNodes{sidebarNode("r", "terminated")}, []*model.WorkItems{sidebarTask("r", "passed"), sidebarTask("r", "failed")}, "failed"},
		{"terminated retains pass", []*model.RequirementNodes{sidebarNode("r", "terminated")}, []*model.WorkItems{sidebarTask("r", "passed")}, "passed"},
		{"terminated unset", []*model.RequirementNodes{sidebarNode("r", "terminated")}, nil, "unreviewed"},
		{"multiple all done", []*model.RequirementNodes{sidebarNode("r1", "done"), sidebarNode("r2", "done")}, []*model.WorkItems{sidebarTask("r2", "failed")}, "failed"},
		{"multiple unfinished", []*model.RequirementNodes{sidebarNode("r1", "done"), sidebarNode("r2", "pending")}, nil, "unreviewed"},
		{"multiple skipped", []*model.RequirementNodes{sidebarNode("r1", "done"), sidebarNode("r2", "skipped")}, nil, "unreviewed"},
		{"multiple failure in second node", []*model.RequirementNodes{sidebarNode("r1", "active"), sidebarNode("r2", "active")}, []*model.WorkItems{sidebarTask("r1", "passed"), sidebarTask("r2", "failed")}, "failed"},
		{"multiple some selected", []*model.RequirementNodes{sidebarNode("r1", "active"), sidebarNode("r2", "active")}, []*model.WorkItems{sidebarTask("r1", "passed"), sidebarTask("r2", "")}, "unreviewed"},
		{"completed node failure included", []*model.RequirementNodes{sidebarNode("r1", "done"), sidebarNode("r2", "active")}, []*model.WorkItems{sidebarTask("r1", "failed"), sidebarTask("r2", "passed")}, "failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &sidebarWorkItems{items: test.items}
			l := sidebarLogic(test.nodes, store)
			for name, build := range sidebarBuilders(l) {
				t.Run(name, func(t *testing.T) {
					got, err := build(&model.Requirements{Id: "req-sidebar"})
					if err != nil {
						t.Fatal(err)
					}
					if result := sidebarJSON(t, got)["reviewResult"]; result != test.want {
						t.Fatalf("got %v, want %s", result, test.want)
					}
				})
			}
			if len(store.requests) != 2 || !reflect.DeepEqual(store.requests[0], []string{"req-sidebar"}) {
				t.Fatalf("must reuse one complete requirement-scoped read per response, got %v", store.requests)
			}
		})
	}
}

func TestRequirementSidebarReviewTaskScope(t *testing.T) {
	items := []*model.WorkItems{sidebarTask("r", "passed")}
	for _, mutate := range []func(*model.WorkItems){
		func(w *model.WorkItems) { w.RequirementId = "other" },
		func(w *model.WorkItems) { w.RequirementNodeId = "test-node" },
		func(w *model.WorkItems) { w.WorkItemType = "review" },
		func(w *model.WorkItems) { w.TaskKind = sql.NullString{String: "delivery", Valid: true} },
		func(w *model.WorkItems) { w.TaskSubType = sql.NullString{} },
		func(w *model.WorkItems) { w.DeletedAt.Valid = true },
	} {
		item := sidebarTask("r", "failed")
		mutate(item)
		items = append(items, item)
	}
	store := &sidebarWorkItems{items: items}
	l := sidebarLogic([]*model.RequirementNodes{sidebarNode("r", "active"), {Id: "test-node", NodeCode: "test", RequirementPhaseId: "test-phase", Status: "active"}}, store)
	for name, build := range sidebarBuilders(l) {
		t.Run(name, func(t *testing.T) {
			got, err := build(&model.Requirements{Id: "req-sidebar"})
			if err != nil {
				t.Fatal(err)
			}
			if result := sidebarJSON(t, got)["reviewResult"]; result != "passed" {
				t.Fatalf("unrelated failure leaked into result: %v", result)
			}
		})
	}
}

func TestRequirementSidebarWorkItemReadFailure(t *testing.T) {
	want := errors.New("work items unavailable")
	l := sidebarLogic(nil, &sidebarWorkItems{err: want})
	for name, build := range sidebarBuilders(l) {
		t.Run(name, func(t *testing.T) {
			if _, err := build(&model.Requirements{Id: "req-sidebar"}); !errors.Is(err, want) {
				t.Fatalf("got %v, want propagated error", err)
			}
		})
	}
}

func sidebarLogic(nodes []*model.RequirementNodes, store model.WorkItemsModel) *LifecycleAPILogic {
	sc := &svc.ServiceContext{}
	sc.RequirementPhasesModel = sidebarPhases{}
	sc.RequirementNodesModel = sidebarNodes{nodes: nodes}
	sc.WorkItemsModel = store
	return &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
}

func TestRequirementSidebarCompleteReadAndResultChanges(t *testing.T) {
	items := make([]*model.WorkItems, 101)
	for i := range items {
		items[i] = sidebarTask("r", "passed")
	}
	items[100].ReviewResult.String = "failed"
	store := &sidebarWorkItems{items: items}
	node := sidebarNode("r", "active")
	l := sidebarLogic([]*model.RequirementNodes{node}, store)
	check := func(want string) {
		t.Helper()
		for _, build := range sidebarBuilders(l) {
			got, err := build(&model.Requirements{Id: "req-sidebar"})
			if err != nil {
				t.Fatal(err)
			}
			if got.ReviewResult != want {
				t.Fatalf("got %s, want %s", got.ReviewResult, want)
			}
		}
	}
	check("failed")
	items[100].ReviewResult = sql.NullString{}
	check("unreviewed")
	items[100].ReviewResult = sql.NullString{String: "failed", Valid: true}
	items[100].DeletedAt.Valid = true
	check("passed")
	node.Status = "pending"
	check("passed")
	node.Status = "active"
	check("passed")
}

func TestRequirementSidebarHiddenReviewNodesExcluded(t *testing.T) {
	phases := []types.LifecyclePhase{{PhaseCode: "REVIEW", Cards: []types.LifecyclePhaseCard{
		{RequirementNodeID: "visible", Status: "done", Visible: true},
		{RequirementNodeID: "hidden", Status: "active", Visible: false},
	}}}
	if got := resolveRequirementReviewResult("req-sidebar", phases, []*model.WorkItems{sidebarTask("visible", "passed"), sidebarTask("hidden", "failed")}); got != "passed" {
		t.Fatalf("hidden node affected result: %s", got)
	}
}
