package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestRedactHiddenScheduleTaskHidesRequirementInfo(t *testing.T) {
	task := types.UserBusyTask{
		WorkItemID:      "wi-1",
		Title:           "开发联调",
		RequirementID:   "req-1",
		RequirementName: "Codrive 平台效能度量系统",
		PlannedStart:    "2026-11-02",
		PlannedEnd:      "2026-11-03",
		CanView:         true,
	}

	redactHiddenScheduleTask(&task)

	if task.CanView {
		t.Fatal("hidden schedule task remains viewable")
	}
	if task.Title != "******" || task.RequirementName != "******" {
		t.Fatalf("title=%q requirementName=%q", task.Title, task.RequirementName)
	}
	if strings.Contains(task.Title+task.RequirementName, "开发") || strings.Contains(task.Title+task.RequirementName, "Codrive") {
		t.Fatal("real requirement info leaked into the masked task")
	}
	if task.RequirementID != "req-1" || task.WorkItemID != "wi-1" {
		t.Fatalf("identity changed: %+v", task)
	}
}
