package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

const scheduleQueryRequirementID = "00000000-0000-0000-0000-000000000001"
const scheduleQueryBillID = "00000000-0000-0000-0000-000000000002"
const scheduleQueryRinaID = "00000000-0000-0000-0000-000000000003"

type scheduleQueryRequirements struct {
	model.RequirementsModel
	err error
}

func (m *scheduleQueryRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: scheduleQueryRequirementID, RequirementNo: "REQ-51", Title: "排期验收"}, m.err
}

type scheduleQueryNodes struct{ model.RequirementNodesModel }

func (*scheduleQueryNodes) FindByRequirements(context.Context, []string) ([]*model.RequirementNodes, error) {
	return []*model.RequirementNodes{
		{Id: "empty", RequirementId: scheduleQueryRequirementID, RequirementPhaseId: "p", NodeCode: "P3", Title: "无任务", SortOrder: 2},
		{Id: "node", RequirementId: scheduleQueryRequirementID, RequirementPhaseId: "p", NodeCode: "P2", Title: "竞品分析", SortOrder: 1},
	}, nil
}

type scheduleQueryWorkItems struct {
	model.WorkItemsModel
	rows  []*model.WorkItems
	err   error
	calls int
}

func (m *scheduleQueryWorkItems) FindByRequirementIDs(_ context.Context, ids []string) ([]*model.WorkItems, error) {
	m.calls++
	if len(ids) != 1 || ids[0] != scheduleQueryRequirementID {
		return nil, errors.New("unexpected requirement query")
	}
	return m.rows, m.err
}

type scheduleQueryUsers struct {
	model.UsersModel
	err   error
	calls int
}

func (m *scheduleQueryUsers) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	m.calls++
	if len(ids) != 2 {
		return nil, errors.New("assignees must be loaded in one batch")
	}
	return []*model.Users{{Id: scheduleQueryBillID, Username: "Bill"}, {Id: scheduleQueryRinaID, Username: "Rina"}}, m.err
}

func scheduleQueryTime(value string) sql.NullTime {
	parsed, err := time.Parse(time.RFC3339, value)
	return sql.NullTime{Time: parsed, Valid: err == nil}
}

func newScheduleQueryFixture() (*AgentMCPLogic, *scheduleQueryWorkItems, *scheduleQueryUsers, *scheduleQueryRequirements) {
	items := &scheduleQueryWorkItems{rows: []*model.WorkItems{
		{Id: "bill-1", RequirementId: scheduleQueryRequirementID, RequirementNodeId: "node", WorkItemType: "requirement", Title: "分析", Status: "pending", AssigneeUserId: sql.NullString{String: scheduleQueryBillID, Valid: true}, PlannedStartAt: scheduleQueryTime("2026-05-10T16:00:00Z"), PlannedEndAt: scheduleQueryTime("2026-05-12T15:59:59Z")},
		{Id: "rina-1", RequirementId: scheduleQueryRequirementID, RequirementNodeId: "node", WorkItemType: "requirement", Title: "复核", Status: "in_progress", AssigneeUserId: sql.NullString{String: scheduleQueryRinaID, Valid: true}, PlannedStartAt: scheduleQueryTime("2026-05-11T16:00:00Z"), PlannedEndAt: scheduleQueryTime("2026-05-14T15:59:59Z")},
		{Id: "bill-2", RequirementId: scheduleQueryRequirementID, RequirementNodeId: "node", WorkItemType: "requirement", Title: "尚未排期", AssigneeUserId: sql.NullString{String: scheduleQueryBillID, Valid: true}},
		{Id: "unassigned", RequirementId: scheduleQueryRequirementID, RequirementNodeId: "node", WorkItemType: "requirement", Title: "未分配"},
	}}
	users := &scheduleQueryUsers{}
	requirements := &scheduleQueryRequirements{}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, RequirementNodesModel: &scheduleQueryNodes{}, WorkItemsModel: items, UsersModel: users}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	lifecycle := &LifecycleAPILogic{ctx: ctx, svcCtx: svcCtx}
	return &AgentMCPLogic{ctx: ctx, svcCtx: svcCtx, lifecycle: lifecycle}, items, users, requirements
}

func TestREQ10096ScheduleQueryPairsEachAssigneeWithOwnTasks(t *testing.T) {
	l, workItems, users, _ := newScheduleQueryFixture()
	out, err := l.QueryAgentSchedules(&types.AgentScheduleQueryRequest{Scope: "requirement_nodes", Requirement: scheduleQueryRequirementID})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 4 {
		t.Fatalf("must retain Bill/Rina/unassigned and empty node independently: %+v", out.Items)
	}
	if out.Items[0].Assignee.ID != scheduleQueryBillID || out.Items[0].PlannedEnd != "2026-05-12T15:59:59Z" || out.Items[1].Assignee.ID != scheduleQueryRinaID || out.Items[1].PlannedStart != "2026-05-11T16:00:00Z" {
		t.Fatalf("node-wide min/max must never be copied to every assignee: %+v", out.Items)
	}
	if out.Items[2].Assignee != nil || out.Items[2].PlannedStart != "" || out.Items[3].Node.NodeCode != "P3" {
		t.Fatal(out.Items)
	}
	raw, _ := json.Marshal(out)
	var body struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	_ = json.Unmarshal(raw, &body)
	if string(body.Items[0]["planned_start_date"]) != `"2026-05-11"` || string(body.Items[1]["planned_end_date"]) != `"2026-05-14"` {
		t.Fatalf("calendar dates must match the East-8 page: %s", raw)
	}
	var tasks []types.AgentNodeScheduleTask
	_ = json.Unmarshal(body.Items[0]["tasks"], &tasks)
	if len(tasks) != 2 || tasks[0].ID != "bill-1" || tasks[0].AssigneeName != "Bill" || tasks[0].PlannedStart != "2026-05-11" || tasks[1].PlannedStart != "" {
		t.Fatalf("individual task dates must survive instead of only owner span: %s", raw)
	}
	if workItems.calls != 1 || users.calls != 1 {
		t.Fatalf("batch once, no N+1: work_items=%d users=%d", workItems.calls, users.calls)
	}
}

func TestREQ10096ScheduleQueryDependencyFailuresDoNotInventSchedules(t *testing.T) {
	for _, dependency := range []string{"requirement", "work_items", "users"} {
		t.Run(dependency, func(t *testing.T) {
			l, items, users, requirements := newScheduleQueryFixture()
			failure := errors.New("dependency unavailable")
			switch dependency {
			case "requirement":
				requirements.err = failure
			case "work_items":
				items.err = failure
			case "users":
				users.err = failure
			}
			out, err := l.QueryAgentSchedules(&types.AgentScheduleQueryRequest{Scope: "requirement_nodes", Requirement: scheduleQueryRequirementID})
			if !errors.Is(err, failure) || out != nil {
				t.Fatalf("do not return fabricated partial dates on dependency failure: out=%+v err=%v", out, err)
			}
			if dependency == "requirement" && items.calls != 0 {
				t.Fatal("must check requirement readability before loading tasks")
			}
		})
	}
}

func TestREQ10096ScheduleQueryIgnoresNonExecutionAndOutOfScopeRows(t *testing.T) {
	l, items, _, _ := newScheduleQueryFixture()
	for _, change := range []func(*model.WorkItems){
		func(w *model.WorkItems) { w.WorkItemType = "review" },
		func(w *model.WorkItems) { w.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true} },
		func(w *model.WorkItems) { w.RequirementId = "other-requirement" },
		func(w *model.WorkItems) { w.RequirementNodeId = "other-node" },
	} {
		row := *items.rows[0]
		row.Id = "excluded"
		row.PlannedStartAt = scheduleQueryTime("2020-01-01T00:00:00Z")
		change(&row)
		items.rows = append(items.rows, &row)
	}
	items.rows = append(items.rows, nil)
	out, err := l.QueryAgentSchedules(&types.AgentScheduleQueryRequest{Scope: "requirement_nodes", Requirement: scheduleQueryRequirementID})
	if err != nil || len(out.Items) != 4 || out.Items[0].PlannedStartDate != "2026-05-11" || len(out.Items[0].Tasks) != 2 {
		t.Fatalf("non-execution rows must not pollute dates: %+v %v", out, err)
	}
}

func TestREQ10096ScheduleQueryNoDatesDoNotInheritOtherOwnersDates(t *testing.T) {
	l, items, _, _ := newScheduleQueryFixture()
	items.rows[1].PlannedStartAt = sql.NullTime{}
	items.rows[1].PlannedEndAt = sql.NullTime{}
	out, err := l.QueryAgentSchedules(&types.AgentScheduleQueryRequest{Scope: "requirement_nodes", Requirement: scheduleQueryRequirementID})
	if err != nil {
		t.Fatal(err)
	}
	if out.Items[1].PlannedStart != "" || out.Items[1].PlannedEnd != "" || out.Items[1].PlannedStartDate != "" || out.Items[1].Tasks[0].AssigneeName != "Rina" {
		t.Fatal(out.Items[1])
	}
}

func TestREQ10096ScheduleQueryEmptyAndUnauthenticated(t *testing.T) {
	l, items, users, _ := newScheduleQueryFixture()
	items.rows = nil
	out, err := l.QueryAgentSchedules(&types.AgentScheduleQueryRequest{Scope: "requirement_nodes", Requirement: scheduleQueryRequirementID})
	if err != nil || len(out.Items) != 2 || out.Items[0].PlannedStart != "" || users.calls != 0 {
		t.Fatalf("empty nodes are still visible without fabricated owners: %+v %v", out, err)
	}
	l.lifecycle.ctx = context.Background()
	before := items.calls
	out, err = l.QueryAgentSchedules(&types.AgentScheduleQueryRequest{Scope: "requirement_nodes", Requirement: scheduleQueryRequirementID})
	if err == nil || out != nil || items.calls != before {
		t.Fatal("readability must reject before loading schedules", out, err)
	}
}
