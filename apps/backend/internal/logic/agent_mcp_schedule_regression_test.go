package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
	"time"
)

func TestREQ10096CurrentNodeScheduleMatchesCalendarAndOwners(t *testing.T) {
	l, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	start, _ := time.Parse(time.RFC3339, "2026-11-09T16:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-11-11T15:59:59Z")
	tasks := `[{"id":"task-1","title":"开发任务","status":"pending","assignee_user_id":"owner-1","assignee_name":"Bill-BE-TST","planned_start":"2026-11-10","planned_end":"2026-11-11"}]`
	mock.ExpectQuery(`(?s)SELECT n.started_at,.*FROM requirement_nodes n.*`).WithArgs("review", "node-dev").
		WillReturnRows(sqlmock.NewRows([]string{"started_at", "node_code", "tasks_total", "tasks_pending", "tasks_in_progress", "tasks_completed", "planned_start", "planned_end", "tasks"}).AddRow(nil, "design_2", 1, 1, 0, 0, start, end, tasks))
	detail := l.buildAgentCurrentNodeDetail("需求开发", "pending", testAgentPhasesForCurrentNode(), nil)
	if detail.PlannedStart != "2026-11-10" || detail.PlannedEnd != "2026-11-11" {
		t.Errorf("排期与东八区页面不一致: %+v", detail)
	}
	raw, _ := json.Marshal(detail)
	var actual map[string]any
	_ = json.Unmarshal(raw, &actual)
	got, ok := actual["tasks"].([]any)
	if !ok || len(got) != 1 {
		t.Fatalf("当前节点必须带真实任务排期与负责人: %s", raw)
	}
	task := got[0].(map[string]any)
	if task["assignee_name"] != "Bill-BE-TST" || task["planned_start"] != "2026-11-10" || task["id"] != "task-1" {
		t.Fatalf("任务/负责人配对丢失: %v", task)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type scheduleOwnersModel struct {
	model.UsersModel
	calls int
	err   error
}

func (m *scheduleOwnersModel) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	m.calls++
	if len(ids) != 2 {
		return nil, errors.New("owners must be batched")
	}
	return []*model.Users{{Id: "bill", Username: "Bill"}, {Id: "rina", Username: "Rina"}}, m.err
}
func TestREQ10096AllTaskSchedulesKeepDatesOwnersAndOriginalTimestamps(t *testing.T) {
	start, _ := time.Parse(time.RFC3339, "2026-11-09T16:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-11-11T15:59:59Z")
	owners := &scheduleOwnersModel{}
	rows := []*model.WorkItems{
		{Id: "a", Title: "开发", AssigneeUserId: sql.NullString{String: "bill", Valid: true}, PlannedStartAt: sql.NullTime{Time: start, Valid: true}, PlannedEndAt: sql.NullTime{Time: end, Valid: true}},
		{Id: "b", Title: "测试", AssigneeUserId: sql.NullString{String: "rina", Valid: true}},
		{Id: "c", Title: "未分配"},
	}
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: owners, WorkItemsModel: &requirementContextWorkItemsModel{rows: rows}}}}
	out := &types.AgentRequirementContextResponse{}
	if err := l.loadRequirementContextSections("req-1", []string{"work_items"}, out); err != nil {
		t.Fatal(err)
	}
	if len(out.WorkItems) != 3 || owners.calls != 1 {
		t.Fatal(out, owners.calls)
	}
	a := out.WorkItems[0]
	if a.AssigneeName != "Bill" || a.PlannedStartDate != "2026-11-10" || a.PlannedEndDate != "2026-11-11" || a.PlannedStartAt == nil || *a.PlannedStartAt != "2026-11-09T16:00:00Z" {
		t.Fatal(a)
	}
	if out.WorkItems[1].AssigneeName != "Rina" || out.WorkItems[1].PlannedStartDate != "" || out.WorkItems[2].AssigneeName != "" {
		t.Fatal(out.WorkItems)
	}
	owners.err = errors.New("owners unavailable")
	if err := l.loadRequirementContextSections("req-1", []string{"work_items"}, out); !errors.Is(err, owners.err) {
		t.Fatalf("must not invent owners on lookup failure: %v", err)
	}
}
