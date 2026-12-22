package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type projectScheduleNodesFixture struct {
	model.RequirementNodesModel
	rows []*model.RequirementNodes
}

func (f projectScheduleNodesFixture) FindByRequirements(context.Context, []string) ([]*model.RequirementNodes, error) {
	return f.rows, nil
}

type projectScheduleWorkItemsFixture struct {
	model.WorkItemsModel
	rows []*model.WorkItems
}

func (f projectScheduleWorkItemsFixture) FindByRequirementIDs(context.Context, []string) ([]*model.WorkItems, error) {
	return f.rows, nil
}

func TestProjectScheduleUsesActualUnskippedNodes(t *testing.T) {
	codes := []string{"start_1", "research_1", "review_1", "scheduling_1", "implement_1", "test_1", "pre_release_1", "release_1", "custom_delivery"}
	nodes := []*model.RequirementNodes{}
	for i, code := range codes {
		nodes = append(nodes, &model.RequirementNodes{Id: code, RequirementId: "regular", NodeCode: code, Title: code, Status: "pending", SortOrder: int64(i)})
	}
	nodes[6].Status = "skipped"
	nodes = append(nodes, &model.RequirementNodes{Id: "quick-dev", RequirementId: "quick", NodeCode: "implement_1", Title: "开发联调", Status: "active"})
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementNodesModel: projectScheduleNodesFixture{rows: nodes},
		WorkItemsModel: projectScheduleWorkItemsFixture{rows: []*model.WorkItems{
			{RequirementNodeId: "pre_release_1", PlannedEndAt: sql.NullTime{Time: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true}},
		}},
	}})
	got, err := l.ListProjectRequirementNodeSchedules([]string{"regular", "quick"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"research_1", "implement_1", "test_1", "release_1", "custom_delivery"}
	if len(got["regular"]) != len(want) {
		t.Fatalf("regular nodes = %+v", got["regular"])
	}
	for i, code := range want {
		if got["regular"][i].RequirementNodeID != code {
			t.Fatalf("node %d = %s, want %s", i, got["regular"][i].RequirementNodeID, code)
		}
	}
	if len(got["quick"]) != 1 || got["quick"][0].RequirementNodeID != "quick-dev" {
		t.Fatalf("quick fabricated nodes: %+v", got["quick"])
	}
	if _, end := projectScheduleBoundsFromNodes(got["regular"]); end != nil {
		t.Fatal("skipped node affected range")
	}
	all, err := l.ListRequirementsNodeSchedules([]string{"regular"})
	if err != nil || len(all["regular"]) != len(codes) {
		t.Fatalf("shared node schedule changed: %v %+v", err, all)
	}
}
