package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestExtractScheduleFilterFromCalendarRequest(t *testing.T) {
	filter := QueryFilterNode{
		Logic: "and",
		Children: []QueryFilterNode{
			{Field: "keyword", Operator: "contains", Value: "筛选体验"},
			{Field: "assignee_user", Operator: "in", Value: []string{"abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10"}},
			{Field: "planned_end_at", Operator: "date_range_overlap", Value: []string{"2026-09-14", "2026-09-17"}},
			{Field: "task_scope", Operator: "all_not_in", Value: []string{"completed"}},
		},
	}

	if got := extractKeywordFromFilter(&filter); got != "筛选体验" {
		t.Fatalf("keyword = %q, want 筛选体验", got)
	}
	start, end := extractDateRangeFromFilter(&filter)
	if start != "2026-09-14" || end != "2026-09-17" {
		t.Fatalf("date range = %s/%s, want 2026-09-14/2026-09-17", start, end)
	}
}

func TestAttachScheduleMissionsKeepsDemandsHistoricalAndAddsMissions(t *testing.T) {
	people := []schedulePerson{{
		UserID:           "abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10",
		Username:         "Sara",
		ScheduledCount:   1,
		UnscheduledCount: 0,
		Demands: []scheduleDemand{{
			RequirementID: "0722ad26-2515-465d-acc5-865de8df7dc6",
			Title:         "需求标题",
			Tasks: []scheduleTask{{
				WorkItemID: "ae041f3c-9a3e-efe1-15ec-9fb2c3e21a6f",
				Title:      "实现卡片",
			}},
		}},
	}}
	missions := []scheduleMission{{
		MissionID:    "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f",
		MissionNo:    "MIS-0001",
		Title:        "完善任务中心筛选体验",
		Priority:     "P1",
		Status:       "in_progress",
		PlannedStart: "2026-09-14",
		PlannedEnd:   "2026-09-17",
		OwnerUserID:  "abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10",
	}}

	got := attachScheduleMissions(people, missions, map[string]int{"abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10": 1})
	if len(got) != 1 {
		t.Fatalf("people len = %d, want 1", len(got))
	}
	if len(got[0].Demands) != 1 || len(got[0].Demands[0].Tasks) != 1 || got[0].Demands[0].Tasks[0].WorkItemID != "ae041f3c-9a3e-efe1-15ec-9fb2c3e21a6f" {
		t.Fatalf("historical demands mutated: %+v", got[0].Demands)
	}
	if len(got[0].Missions) != 1 || got[0].Missions[0].MissionID != "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f" {
		t.Fatalf("missions = %+v", got[0].Missions)
	}
	if got[0].ScheduledCount != 2 {
		t.Fatalf("scheduledCount = %d, want 2", got[0].ScheduledCount)
	}
	if got[0].UnscheduledCount != 1 {
		t.Fatalf("unscheduledCount = %d, want 1", got[0].UnscheduledCount)
	}

	raw, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"missions"`) || strings.Contains(string(raw), `"missionId":"ae041f3c`) {
		t.Fatalf("json missing missions or mixed work items: %s", raw)
	}
}

func TestAttachScheduleMissionsAddsOwnerOnlyPeople(t *testing.T) {
	got := attachScheduleMissions(nil, []scheduleMission{{
		MissionID:   "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f",
		Title:       "完善任务中心筛选体验",
		OwnerUserID: "abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10",
	}}, nil)
	if len(got) != 1 || got[0].UserID != "abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10" {
		t.Fatalf("owner-only people = %+v", got)
	}
	if len(got[0].Demands) != 0 {
		t.Fatalf("missions must not be stuffed into demands: %+v", got[0].Demands)
	}
}

func TestBatchGetScheduleMissionsFiltersBySpaceOwnerAndRange(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	start := time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)SELECT missions\.id.*FROM "missions" JOIN mission_members mm ON mm\.mission_id = missions\.id AND mm\.deleted_at IS NULL AND mm\.member_type = 'OWNER' WHERE \(missions\.deleted_at IS NULL AND missions\.space_id = \$1\) AND mm\.user_id IN \(\$2\) AND \(\(missions\.title ILIKE \$3 OR missions\.mission_no ILIKE \$4\)\) AND missions\.status NOT IN \(\$5\).*planned_start_at::date <= \$6::date AND missions\.planned_end_at::date >= \$7::date`).
		WithArgs(
			"3c1c0d2a-7b4e-4d5f-9a21-8f6e2c1b0a99",
			"abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10",
			"%筛选体验%",
			"%筛选体验%",
			"completed",
			"2026-09-17",
			"2026-09-14",
		).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "mission_no", "title", "priority", "status", "planned_start_at", "planned_end_at", "owner_user_id",
		}).AddRow(
			"6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f",
			"1",
			"完善任务中心筛选体验",
			"P1",
			"in_progress",
			&start,
			&end,
			"abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10",
		))

	logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	missions, unscheduled, err := logic.batchGetScheduleMissions(
		"3c1c0d2a-7b4e-4d5f-9a21-8f6e2c1b0a99",
		QueryFilterNode{
			Logic: "and",
			Children: []QueryFilterNode{
				{Field: "keyword", Operator: "contains", Value: "筛选体验"},
				{Field: "assignee_user", Operator: "in", Value: []string{"abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10"}},
				{Field: "planned_end_at", Operator: "date_range_overlap", Value: []string{"2026-09-14", "2026-09-17"}},
				{Field: "task_scope", Operator: "all_not_in", Value: []string{"completed"}},
			},
		},
		[]string{"abf2f1ad-f52e-4f15-9d7f-b6d657f6fb10"},
	)
	if err != nil {
		t.Fatalf("batchGetScheduleMissions: %v", err)
	}
	if len(missions) != 1 || missions[0].MissionID != "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f" {
		t.Fatalf("missions = %+v", missions)
	}
	if missions[0].MissionNo != "MIS-0001" {
		t.Fatalf("MissionNo = %q, want MIS-0001", missions[0].MissionNo)
	}
	if missions[0].PlannedStart != "2026-09-14" || missions[0].PlannedEnd != "2026-09-17" {
		t.Fatalf("mission dates = %s/%s", missions[0].PlannedStart, missions[0].PlannedEnd)
	}
	if len(unscheduled) != 0 {
		t.Fatalf("unscheduled = %+v", unscheduled)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestExtractPlannedDateRangeFromFilter(t *testing.T) {
	filter := QueryFilterNode{
		Logic: "and",
		Children: []QueryFilterNode{
			{Field: "assignee_user", Operator: "in", Value: []any{"user-1"}},
			{Field: "planned_end_at", Operator: "date_range_overlap", Value: []any{"2026-09-01", "2026-09-30"}},
		},
	}
	got := extractPlannedDateRangeFromFilter(&filter)
	if got == nil {
		t.Fatal("expected calendar range")
	}
	if got.start != "2026-09-01" || got.end != "2026-09-30" {
		t.Fatalf("unexpected range: %+v", got)
	}

	nested := QueryFilterNode{
		Logic: "and",
		Children: []QueryFilterNode{
			{
				Logic: "or",
				Children: []QueryFilterNode{
					{Field: "planned_end_at", Operator: "date_range_overlap", Value: []any{"2026-01-15", "2026-01-20"}},
				},
			},
		},
	}
	got = extractPlannedDateRangeFromFilter(&nested)
	if got == nil || got.start != "2026-01-15" || got.end != "2026-01-20" {
		t.Fatalf("unexpected nested range: %+v", got)
	}

	if extractPlannedDateRangeFromFilter(nil) != nil {
		t.Fatal("expected nil for empty filter")
	}
}

func TestWorkItemMatchesTaskScope(t *testing.T) {
	if !workItemMatchesTaskScope("in_progress", nil) {
		t.Fatal("nil task scope should match all statuses")
	}

	includeCompleted := &taskScopeFilter{values: []string{"all"}, negated: false}
	if !workItemMatchesTaskScope("completed", includeCompleted) {
		t.Fatal("all scope should include completed")
	}

	excludeCompleted := &taskScopeFilter{values: []string{"completed"}, negated: true}
	if workItemMatchesTaskScope("completed", excludeCompleted) {
		t.Fatal("completed should be excluded")
	}
	if !workItemMatchesTaskScope("in_progress", excludeCompleted) {
		t.Fatal("in_progress should remain when completed excluded")
	}

	onlyCompleted := &taskScopeFilter{values: []string{"completed"}, negated: false}
	if workItemMatchesTaskScope("in_progress", onlyCompleted) {
		t.Fatal("in_progress should not match completed-only scope")
	}
}

func TestIsCompletedScheduledWorkItem(t *testing.T) {
	end := "2026-09-10"
	if !isCompletedScheduledWorkItem("completed", &end) {
		t.Fatal("expected completed scheduled work item")
	}
	if isCompletedScheduledWorkItem("completed", nil) {
		t.Fatal("expected nil planned end to be rejected")
	}
	if isCompletedScheduledWorkItem("in_progress", &end) {
		t.Fatal("expected non-completed status to be rejected")
	}
}

func TestCountUnscheduledDemands(t *testing.T) {
	demands := []scheduleUnscheduledDemand{{
		RequirementID: "req-1",
		Tasks: []scheduleTask{
			{WorkItemID: "wi-1", PlannedEnd: ""},
			{WorkItemID: "wi-2", PlannedEnd: "2026-09-10"},
		},
	}, {
		RequirementID: "req-2",
		Tasks:         []scheduleTask{{WorkItemID: "wi-3", PlannedEnd: ""}},
	}}
	if got := countUnscheduledDemands(demands); got != 2 {
		t.Fatalf("expected 2 unscheduled demands, got %d", got)
	}
}

func TestBuildPersonUnscheduledDemandsGroupsByRequirement(t *testing.T) {
	personUnscheduled := map[string][]scheduleUnscheduledTask{
		"user-1": {
			{WorkItemID: "wi-1", RequirementID: "req-1", Title: "Task A", Status: "pending"},
			{WorkItemID: "wi-2", RequirementID: "req-1", Title: "Task B", Status: "pending"},
			{WorkItemID: "wi-3", RequirementID: "req-2", Title: "Task C", Status: "pending"},
		},
	}
	reqMap := map[string]requirementInfo{
		"req-1": {title: "需求 A", status: "active", phase: "开发"},
		"req-2": {title: "需求 B", status: "active", phase: "设计"},
	}

	got := buildPersonUnscheduledDemands(personUnscheduled, reqMap)
	demands := got["user-1"]
	if len(demands) != 2 {
		t.Fatalf("expected 2 demands, got %d", len(demands))
	}

	taskCount := 0
	for _, demand := range demands {
		taskCount += len(demand.Tasks)
	}
	if taskCount != 3 {
		t.Fatalf("expected 3 tasks total, got %d", taskCount)
	}
}

func TestIsExcludedUnscheduledRequirementStatus(t *testing.T) {
	for _, status := range []string{"TERMINATED", "terminated", "DONE", "done", "COMPLETED", "completed"} {
		if !isExcludedUnscheduledRequirementStatus(status) {
			t.Fatalf("expected %q to be excluded", status)
		}
	}
	for _, status := range []string{"ACTIVE", "PENDING", "in_progress", ""} {
		if isExcludedUnscheduledRequirementStatus(status) {
			t.Fatalf("expected %q to remain eligible", status)
		}
	}
}

func TestBuildPersonUnscheduledDemandsSkipsCompletedRequirements(t *testing.T) {
	personUnscheduled := map[string][]scheduleUnscheduledTask{
		"user-1": {
			{WorkItemID: "wi-1", RequirementID: "req-done", Title: "Todo", Status: "pending"},
			{WorkItemID: "wi-2", RequirementID: "req-terminated", Title: "Todo", Status: "pending"},
		},
	}
	reqMap := map[string]requirementInfo{
		"req-done":       {title: "已完成需求", status: "DONE"},
		"req-terminated": {title: "已终止需求", status: "TERMINATED"},
	}

	got := buildPersonUnscheduledDemands(personUnscheduled, reqMap)
	if len(got["user-1"]) != 0 {
		t.Fatalf("expected terminal/completed requirements to be excluded, got %#v", got["user-1"])
	}
}

func TestBuildPersonUnscheduledDemandsSkipsCompletedOnlyRequirements(t *testing.T) {
	end := "2026-09-10"
	personUnscheduled := map[string][]scheduleUnscheduledTask{
		"user-1": {
			{WorkItemID: "wi-1", RequirementID: "req-1", Title: "Done", Status: "completed", PlannedEnd: end},
			{WorkItemID: "wi-2", RequirementID: "req-2", Title: "Todo", Status: "pending"},
		},
	}
	reqMap := map[string]requirementInfo{
		"req-1": {title: "需求 A"},
		"req-2": {title: "需求 B"},
	}

	got := buildPersonUnscheduledDemands(personUnscheduled, reqMap)
	demands := got["user-1"]
	if len(demands) != 1 {
		t.Fatalf("expected 1 demand, got %d", len(demands))
	}
	if demands[0].RequirementID != "req-2" {
		t.Fatalf("unexpected requirement: %s", demands[0].RequirementID)
	}
	if countUnscheduledDemands(demands) != 1 {
		t.Fatalf("expected 1 unscheduled demand, got %d", countUnscheduledDemands(demands))
	}
}

func TestParseScheduleEstimateDaysVal(t *testing.T) {
	if got := parseScheduleEstimateDaysVal(nil); got != nil {
		t.Fatalf("nil => %#v", got)
	}
	if got := parseScheduleEstimateDaysVal(""); got != nil {
		t.Fatalf("empty => %#v", got)
	}
	if got := parseScheduleEstimateDaysVal("0"); got == nil || *got != 0 {
		t.Fatalf("string 0 => %#v", got)
	}
	if got := parseScheduleEstimateDaysVal("1.50"); got == nil || *got != 1.5 {
		t.Fatalf("string 1.50 => %#v", got)
	}
	if got := parseScheduleEstimateDaysVal([]byte("2")); got == nil || *got != 2 {
		t.Fatalf("bytes => %#v", got)
	}
	if got := parseScheduleEstimateDaysVal(float64(3)); got == nil || *got != 3 {
		t.Fatalf("float64 => %#v", got)
	}
}

func TestSumScheduleTaskEstimateDays(t *testing.T) {
	oneHalf := 1.5
	two := 2.0
	zero := 0.0
	tasks := []scheduleTask{
		{WorkItemID: "a", EstimateDays: &oneHalf},
		{WorkItemID: "b", EstimateDays: &two},
		{WorkItemID: "c"},
	}
	got := sumScheduleTaskEstimateDays(tasks)
	if got == nil || *got != 3.5 {
		t.Fatalf("sum = %v, want 3.5", got)
	}
	if got := sumScheduleTaskEstimateDays([]scheduleTask{{WorkItemID: "z", EstimateDays: &zero}}); got == nil || *got != 0 {
		t.Fatalf("zero sum = %v, want 0", got)
	}
	if got := sumScheduleTaskEstimateDays([]scheduleTask{{WorkItemID: "empty"}}); got != nil {
		t.Fatalf("no estimate sum = %v, want nil", got)
	}
}

func TestScheduleDemandEstimateJSON(t *testing.T) {
	one := 1.0
	twoHalf := 2.5
	total := 3.5
	zero := 0.0
	demand := scheduleDemand{
		RequirementID:     "0722ad26-2515-465d-acc5-865de8df7dc6",
		Title:             "fajfoie1",
		TotalEstimateDays: &total,
		Tasks: []scheduleTask{
			{WorkItemID: "ae041f3c-9a3e-efe1-15ec-9fb2c3e21a6f", Title: "需求验收", EstimateDays: &one},
			{WorkItemID: "wi-2", Title: "开发", EstimateDays: &twoHalf},
			{WorkItemID: "wi-0", Title: "估时0", EstimateDays: &zero},
		},
		CanView: true,
	}
	raw, err := json.Marshal(demand)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{`"totalEstimateDays":3.5`, `"estimateDays":1`, `"estimateDays":2.5`, `"estimateDays":0`} {
		if !strings.Contains(body, want) {
			t.Fatalf("json missing %s: %s", want, body)
		}
	}
}

func TestBuildPersonUnscheduledDemandsSumsEstimateDays(t *testing.T) {
	one := 1.0
	two := 2.0
	personUnscheduled := map[string][]scheduleUnscheduledTask{
		"user-1": {
			{WorkItemID: "wi-1", RequirementID: "req-1", Title: "A", Status: "pending", EstimateDays: &one},
			{WorkItemID: "wi-2", RequirementID: "req-1", Title: "B", Status: "pending", EstimateDays: &two},
		},
	}
	reqMap := map[string]requirementInfo{
		"req-1": {title: "需求 A", status: "active", phase: "开发"},
	}

	got := buildPersonUnscheduledDemands(personUnscheduled, reqMap)
	demands := got["user-1"]
	if len(demands) != 1 {
		t.Fatalf("expected 1 demand, got %d", len(demands))
	}
	if demands[0].TotalEstimateDays == nil || *demands[0].TotalEstimateDays != 3 {
		t.Fatalf("totalEstimateDays = %v, want 3", demands[0].TotalEstimateDays)
	}
	if demands[0].Tasks[0].EstimateDays == nil || *demands[0].Tasks[0].EstimateDays != 1 {
		t.Fatalf("task estimateDays = %#v", demands[0].Tasks[0].EstimateDays)
	}
}
