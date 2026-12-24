package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
)

type memberTaskNodeSyncWorkItems struct {
	model.WorkItemsModel
	total, incomplete, running int64
	reads                      int
}

func (s *memberTaskNodeSyncWorkItems) CountIncompleteByNode(ctx context.Context, _ string) (int64, error) {
	s.reads++
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return s.incomplete, nil
}

func (s *memberTaskNodeSyncWorkItems) Count(_ context.Context, filter model.WorkItemsFilter) (int64, error) {
	if filter.RequirementNodeID != "node-dev" || filter.ExcludeWorkItemType != "review" {
		panic("node aggregation must exclude system review work items")
	}
	if filter.Status == "in_progress" {
		return s.running, nil
	}
	return s.total, nil
}

func TestMemberTaskDeletionRechecksNodeAfterCommit(t *testing.T) {
	for _, tc := range []struct {
		name, status               string
		total, incomplete, running int64
		complete                   bool
	}{
		{"remaining tasks completed", "active", 2, 0, 0, true},
		{"incomplete tasks remain", "active", 2, 1, 1, false},
		{"no remaining tasks", "active", 0, 0, 0, false},
		{"skipped node", "skipped", 2, 0, 0, false},
		{"terminated node", "terminated", 2, 0, 0, false},
		{"already completed node", "done", 2, 0, 0, false},
		{"replacement task added before commit", "active", 3, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
			defer cleanup()
			// Isolate the node runtime output; card/requirement propagation uses
			// the existing WorkItemService path and is tested separately.
			logic.svcCtx.RequirementsModel = nil
			tasks := &memberTaskNodeSyncWorkItems{}
			logic.svcCtx.WorkItemsModel = tasks
			node := &model.RequirementNodes{Id: "node-dev", RequirementId: "req-1", NodeCode: "dev", Title: "需求开发", Status: tc.status}
			logic.svcCtx.RequirementNodesModel = &fakeRequirementNodesModel{store: map[string]*model.RequirementNodes{"node-dev": node}}
			logic.syncNodeStatusesAfterMemberTaskDeletion("req-1", []string{"node-dev", "node-dev", ""})
			if tasks.reads != 0 {
				t.Fatal("aggregation ran before member mutation committed")
			}
			if len(*logic.afterCommit) != 1 {
				t.Fatalf("expected one node recheck, got %d", len(*logic.afterCommit))
			}
			// Final committed state includes any tasks added during replacement.
			tasks.total, tasks.incomplete, tasks.running = tc.total, tc.incomplete, tc.running
			if tc.complete {
				mock.ExpectExec(`UPDATE requirement_nodes SET status = \$1, started_at = \$2, completed_at = \$3, updated_at = \$4, updated_by = \$5 WHERE id = \$6 AND deleted_at IS NULL AND status = \$7`).
					WithArgs("done", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "node-dev", tc.status).
					WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery(`SELECT id, status,.*FROM work_items`).WithArgs("node-dev").
					WillReturnRows(sqlmock.NewRows([]string{"id", "status", "review_type", "blocks_next"}))
				mock.ExpectQuery(`SELECT COALESCE.*FROM requirement_nodes n`).WithArgs("node-dev").
					WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow("开发中"))
				mock.ExpectQuery(`SELECT r\.id,.*AS status_text,\s*rn_visible\.title AS node_title FROM requirements r`).WithArgs("req-1").
					WillReturnRows(sqlmock.NewRows([]string{"id", "status_text", "node_title"}))
			}
			callbacks := append([]func(*LifecycleAPILogic){}, (*logic.afterCommit)...)
			committed := *logic
			committed.afterCommit = nil
			// The HTTP request may have finished before after-commit work runs.
			requestContext, cancel := context.WithCancel(logic.ctx)
			cancel()
			committed.ctx = requestContext
			for _, run := range callbacks {
				run(&committed)
			}
			want := tc.status
			if tc.complete {
				want = "done"
			}
			if node.Status != want || node.CompletedAt.Valid != tc.complete {
				t.Fatalf("node status=%s completedAt=%v, want status=%s completedAt=%v", node.Status, node.CompletedAt.Valid, want, tc.complete)
			}
			if tasks.reads != 1 {
				t.Fatalf("node aggregation reads=%d, want 1", tasks.reads)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRuleMemberTaskDeletionSchedulesNodeRecheck(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	rules := `[{"ruleKey":"dev","title":"开发","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery"}]`
	mock.ExpectQuery(`SELECT id,node_code,title,status,skip_task_generation,default_task_rules FROM requirement_nodes`).WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}).AddRow("node-dev", "dev", "开发", "in_progress", false, rules))
	mock.ExpectQuery(`SELECT role_key FROM roles`).WithArgs("11111111-1111-4111-8111-111111111111").
		WillReturnRows(sqlmock.NewRows([]string{"role_key"}).AddRow("FE"))
	mock.ExpectQuery(`SELECT id,status FROM work_items`).WithArgs("req-1", "node-dev", "dev", "removed-user").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("wi-1", "pending"))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).WithArgs("wi-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).WithArgs("wi-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = .* WHERE id =`).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "wi-1").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := logic.syncRuleTasksFromMembersDelta("req-1", memberTaskNodeSyncMembers("removed-user", "remaining-user"), memberTaskNodeSyncMembers("remaining-user")); err != nil {
		t.Fatal(err)
	}
	if len(*logic.afterCommit) != 1 {
		t.Fatalf("expected node recheck after rule task deletion, got %d", len(*logic.afterCommit))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func memberTaskNodeSyncMembers(users ...string) []types.CreateLifecycleProjectMemberRoleGroup {
	return []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "FE", Users: users}}
}
