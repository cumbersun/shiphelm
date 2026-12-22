package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func int64PtrForTaskManagementTest(v int64) *int64 {
	return &v
}

func floatPtrForTaskManagementTest(v float64) *float64 {
	return &v
}

func TestBuildLifecycleTaskManagementRowsAddsDefaultDevRowsAndDocuments(t *testing.T) {
	t.Parallel()

	rows := buildLifecycleTaskManagementRows(lifecycleTaskManagementNodeInput{
		NodeID: "node-dev",
		CardID: "V3",
		Title:  "代码实现与审查",
		Series: "V",
		Status: string(types.LifecycleCardStatusActive),
		Role:   &types.LifecycleRoleSummary{Key: "DEV", Name: "研发"},
		Schedules: []types.LifecycleCardSchedule{
			{
				AssigneeUserID: "u-dev-1",
				Assignee:       &types.LifecycleUserSummary{ID: "u-dev-1", UserKey: "dev1", Username: "Dev One"},
				PlannedStartAt: int64PtrForTaskManagementTest(1719792000),
				PlannedEndAt:   int64PtrForTaskManagementTest(1719964800),
				EstimateDays:   floatPtrForTaskManagementTest(2),
			},
			{
				AssigneeUserID: "u-dev-2",
				Assignee:       &types.LifecycleUserSummary{ID: "u-dev-2", UserKey: "dev2", Username: "Dev Two"},
				PlannedStartAt: int64PtrForTaskManagementTest(1719792000),
				PlannedEndAt:   int64PtrForTaskManagementTest(1719964800),
				EstimateDays:   floatPtrForTaskManagementTest(2),
			},
		},
		MemberProgress: &types.LifecycleMemberProgress{
			CanCurrentUserExecute: true,
			Members: []types.LifecycleMemberProgressMember{
				{UserID: "u-dev-1", Username: "Dev One", PartStatus: "running"},
				{UserID: "u-dev-2", Username: "Dev Two", PartStatus: "pending"},
			},
		},
		Documents: []types.LifecycleDocumentOutput{
			{ID: "asset-1", DocumentID: "doc-1", TaskID: "task-1", Name: "技术方案.md", FileName: "tech.md", Format: "markdown", UpdatedAt: 1720000000},
			{ID: "asset-2", DocumentID: "doc-2", TaskID: "task-2", Name: "联调记录.md", FileName: "joint.md", Format: "markdown"},
		},
	}, "u-dev-1")

	wantNames := []string{"技术方案设计", "代码实现与审查", "代码实现与审查", "代码实现与审查·联调"}
	if len(rows) != len(wantNames) {
		t.Fatalf("row count = %d, want %d: %#v", len(rows), len(wantNames), rows)
	}
	for i, wantName := range wantNames {
		if rows[i].Name != wantName {
			t.Fatalf("row[%d].Name = %q, want %q", i, rows[i].Name, wantName)
		}
	}
	if !rows[0].CanExecute || rows[0].AssigneeUserID != "u-dev-1" {
		t.Fatalf("default dev row execute/assignee = %v/%q, want true/u-dev-1", rows[0].CanExecute, rows[0].AssigneeUserID)
	}
	if rows[0].Status != "running" {
		t.Fatalf("default dev row status = %q, want running", rows[0].Status)
	}
	if rows[2].CanExecute || rows[2].ExecuteDisabledReason != "非本人任务" {
		t.Fatalf("other user row execute/reason = %v/%q, want false/非本人任务", rows[2].CanExecute, rows[2].ExecuteDisabledReason)
	}
	if !rows[3].IsLink {
		t.Fatal("last dev row should be marked as link task")
	}
	if len(rows[0].Documents) != 2 || rows[0].Documents[0].Name != "技术方案.md" {
		t.Fatalf("documents = %#v, want first 技术方案.md and count 2", rows[0].Documents)
	}
}

func TestBuildLifecycleTaskManagementRowsAddsDefaultQcRow(t *testing.T) {
	t.Parallel()

	rows := buildLifecycleTaskManagementRows(lifecycleTaskManagementNodeInput{
		NodeID: "node-qc",
		CardID: "T3",
		Title:  "逐模块测试",
		Series: "T",
		Status: string(types.LifecycleCardStatusPending),
		Role:   &types.LifecycleRoleSummary{Key: "QC", Name: "测试"},
		Schedules: []types.LifecycleCardSchedule{
			{
				AssigneeUserID: "u-qc",
				Assignee:       &types.LifecycleUserSummary{ID: "u-qc", UserKey: "qc", Username: "Bree-QC"},
			},
		},
		MemberProgress: &types.LifecycleMemberProgress{
			CanCurrentUserExecute: true,
			Members: []types.LifecycleMemberProgressMember{
				{UserID: "u-qc", Username: "Bree-QC", PartStatus: "pending"},
			},
		},
	}, "u-qc")

	if len(rows) != 2 {
		t.Fatalf("row count = %d, want 2", len(rows))
	}
	if rows[0].Name != "测试用例编写" {
		t.Fatalf("first row name = %q, want 测试用例编写", rows[0].Name)
	}
	if rows[1].Name != "逐模块测试" {
		t.Fatalf("second row name = %q, want 逐模块测试", rows[1].Name)
	}
}

func TestBuildLifecycleTaskManagementRowsFallsBackToUnassignedRow(t *testing.T) {
	t.Parallel()

	rows := buildLifecycleTaskManagementRows(lifecycleTaskManagementNodeInput{
		NodeID: "node-pd",
		CardID: "P1",
		Title:  "需求调研",
		Series: "P",
		Status: string(types.LifecycleCardStatusPending),
	}, "u-current")

	if len(rows) != 1 {
		t.Fatalf("row count = %d, want 1", len(rows))
	}
	if rows[0].AssigneeUserID != "" || rows[0].AssigneeName != "未分配" {
		t.Fatalf("assignee = %q/%q, want empty/未分配", rows[0].AssigneeUserID, rows[0].AssigneeName)
	}
	if rows[0].CanExecute || rows[0].ExecuteDisabledReason != "未分配负责人" {
		t.Fatalf("execute/reason = %v/%q, want false/未分配负责人", rows[0].CanExecute, rows[0].ExecuteDisabledReason)
	}
	if rows[0].Documents == nil {
		t.Fatal("documents should be an empty slice, not nil")
	}
}

func TestBuildLifecycleTaskManagementResponseSkipsSkippedCards(t *testing.T) {
	t.Parallel()

	resp := buildLifecycleTaskManagementResponse("req-1", []lifecycleTaskManagementNodeInput{
		{NodeID: "node-dev", CardID: "V3", Title: "代码实现与审查", Series: "V", Status: string(types.LifecycleCardStatusActive), PhaseOrder: 2, SortOrder: 1},
		{NodeID: "node-qc", CardID: "T3", Title: "逐模块测试", Series: "T", Status: string(types.LifecycleCardStatusSkipped), PhaseOrder: 2, SortOrder: 2},
	}, "u-current")

	if resp.RequirementID != "req-1" {
		t.Fatalf("RequirementID = %q, want req-1", resp.RequirementID)
	}
	if len(resp.Cards) != 1 {
		t.Fatalf("card count = %d, want 1", len(resp.Cards))
	}
	if resp.Cards[0].CardID != "V3" {
		t.Fatalf("card id = %q, want V3", resp.Cards[0].CardID)
	}
}
