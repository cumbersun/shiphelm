package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRequirementMemberParticipatesInTaskSync(t *testing.T) {
	cases := []struct {
		roleKey, memberType string
		want                bool
	}{
		{roleKey: "PD", memberType: "PARTICIPANT", want: true},
		{roleKey: "DEV", memberType: "OWNER", want: true},
		{roleKey: "PD", memberType: "WATCHER", want: false},
		{roleKey: "PM", memberType: "PARTICIPANT", want: false},
		{roleKey: "PMO", memberType: "PARTICIPANT", want: false},
		{roleKey: "pmo", memberType: "OWNER", want: false},
	}
	for _, tc := range cases {
		if got := requirementMemberParticipatesInTaskSync(tc.roleKey, tc.memberType); got != tc.want {
			t.Fatalf("role=%s type=%s got=%v want=%v", tc.roleKey, tc.memberType, got, tc.want)
		}
	}
}

func TestErrIfRequirementMemberRemovalBlockedSkipsPMAndWatcher(t *testing.T) {
	logic, _, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()

	if err := logic.errIfRequirementMemberRemovalBlocked("req-1", "user-1", "PM", "PARTICIPANT"); err != nil {
		t.Fatalf("PM removal should skip task protection: %v", err)
	}
	if err := logic.errIfRequirementMemberRemovalBlocked("req-1", "user-1", "PD", "WATCHER"); err != nil {
		t.Fatalf("WATCHER removal should skip task protection: %v", err)
	}
}

func TestErrIfRequirementMemberRemovalBlocked(t *testing.T) {
	const (
		requirementID = "60d73190-34a1-4406-98cb-405d9f4fa2b4"
		userID        = "f177321a-efdf-41a3-863c-87c451867b53"
		nodeID        = "96e33ec5-2fbd-4967-8d4b-fc377e31143c"
		workItemID    = "8778715b-8ee5-4ece-ed24-c60ac72844b2"
	)

	tests := []struct {
		name        string
		status      string
		finalCount  int64
		assetCount  int64
		wantContain string
	}{
		{name: "completed task", status: "completed", wantContain: "请先到任务页面处理"},
		{name: "FINAL artifact", status: "pending", finalCount: 1, wantContain: "终稿"},
		{name: "other artifacts", status: "pending", assetCount: 1, wantContain: "产出物"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
			defer cleanup()
			expectUserTaskProtectionQuery(mock, requirementID, userID, nodeID, workItemID, tc.status, tc.finalCount, tc.assetCount)

			err := logic.errIfRequirementMemberRemovalBlocked(requirementID, userID, "PD", "PARTICIPANT")
			if err == nil {
				t.Fatal("protected member removal should be blocked")
			}
			if !strings.Contains(err.Error(), tc.wantContain) {
				t.Fatalf("error=%q, want contain %q", err.Error(), tc.wantContain)
			}
			if !strings.Contains(err.Error(), "无法移除角色 PD") {
				t.Fatalf("error=%q, want role prefix", err.Error())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql expectations: %v", err)
			}
		})
	}
}

func TestErrIfRequirementMemberRemovalBlockedAllowsUnprotectedPending(t *testing.T) {
	const (
		requirementID = "cc744a47-d652-4d1e-b51b-b55e3bd36d98"
		userID        = "f177321a-efdf-41a3-863c-87c451867b53"
		nodeID        = "96e33ec5-2fbd-4967-8d4b-fc377e31143c"
		workItemID    = "9f810ff0-0b92-772d-7f5a-de4b08235317"
	)
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	expectUserTaskProtectionQuery(mock, requirementID, userID, nodeID, workItemID, "pending", 0, 0)

	if err := logic.errIfRequirementMemberRemovalBlocked(requirementID, userID, "PD", "PARTICIPANT"); err != nil {
		t.Fatalf("unprotected pending member should be removable: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSyncTasksFromMembersDeltaSkipsPMPMO(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .*default_task_rules.*FROM requirement_nodes`).
		WithArgs("req-pm").
		WillReturnRows(sqlmock.NewRows([]string{"id", "default_task_rules"}))
	mock.ExpectQuery(`SELECT rn\.id as node_id, r\.role_key`).
		WithArgs("req-pm").
		WillReturnRows(sqlmock.NewRows([]string{
			"node_id", "role_key", "node_code", "title", "status", "requirement_id", "skip_task_generation",
		}))

	oldMembers := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PM", Users: []string{"user-pm"}},
	}
	newMembers := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PM", Users: []string{}},
	}
	if err := logic.syncTasksFromMembersDelta("req-pm", oldMembers, newMembers); err != nil {
		t.Fatalf("PM member delta should not sync ordinary tasks: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func expectUserTaskProtectionQuery(
	mock sqlmock.Sqlmock,
	requirementID, userID, nodeID, workItemID, status string,
	finalCount, assetCount int64,
) {
	mock.ExpectQuery(`SELECT rn\.id\s+FROM requirement_nodes rn`).
		WithArgs(requirementID, "PD").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(nodeID))
	mock.ExpectQuery(`SELECT\s+wi\.id as task_id`).
		WithArgs(userID, nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"task_id", "task_status", "has_final_artifact", "has_assets"}).
			AddRow(workItemID, status, finalCount, assetCount))
}
