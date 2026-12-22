package logic

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDevIntegrationAssigneeChangeUpdatesFollowingSameAssigneeTasks(t *testing.T) {
	service, mock, cleanup := newDevFollowService(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000101"
		devNodeID     = "20000000-0000-4000-8000-000000000101"
		testNodeID    = "20000000-0000-4000-8000-000000000102"
		releaseNodeID = "20000000-0000-4000-8000-000000000103"
		sourceID      = "30000000-0000-4000-8000-000000000101"
		testTaskID    = "30000000-0000-4000-8000-000000000102"
		releaseTaskID = "30000000-0000-4000-8000-000000000103"
		oldUser       = "40000000-0000-4000-8000-000000000101"
		newUser       = "40000000-0000-4000-8000-000000000102"
	)

	expectDevIntegrationNode(mock, devNodeID)
	mock.ExpectQuery(`(?s)SELECT wi\.id, wi\.requirement_id.*phase_order.*rn_src\.id::text = \$5`).
		WithArgs(requirementID, oldUser, sourceID, devNodeID, devNodeID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "requirement_node_id", "work_item_type", "title",
			"description", "status", "release_tag", "assignee_user_id", "node_title",
		}).AddRow(
			testTaskID, requirementID, testNodeID, "requirement", "测试验证",
			"", "pending", "", oldUser, "测试验证",
		).AddRow(
			releaseTaskID, requirementID, releaseNodeID, "requirement", "发布",
			"", "pending", "", oldUser, "生产发布",
		))
	mock.ExpectExec(`UPDATE work_items SET assignee_user_id = \$1, updated_at = \$2, updated_by = \$3 WHERE id = \$4`).
		WithArgs(newUser, sqlmock.AnyArg(), nil, testTaskID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`select r.id as role_id, r.role_key as role_key, r.name as role_name[\s\S]*user_roles[\s\S]*ur.user_id = \$1`).
		WithArgs(newUser).
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name"}).AddRow("role-dev", "DEV", "DEV"))
	mock.ExpectExec(`UPDATE work_items SET assignee_user_id = \$1, release_tag = \$2, updated_at = \$3, updated_by = \$4 WHERE id = \$5`).
		WithArgs(newUser, "SERVER", sqlmock.AnyArg(), nil, releaseTaskID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := service.cascadeDevIntegrationAssignee(&model.WorkItems{
		Id: sourceID, RequirementId: requirementID, RequirementNodeId: devNodeID,
		WorkItemType: "requirement", Title: "开发联调", Status: "pending",
		AssigneeUserId: sql.NullString{String: oldUser, Valid: true},
	}, newUser)
	if err != nil {
		t.Fatalf("cascade assignee: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("assignee cascade expectations: %v", err)
	}
}

func TestDevIntegrationDeleteRemovesFollowingSameAssigneeTasks(t *testing.T) {
	service, mock, cleanup := newDevFollowService(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000111"
		devNodeID     = "20000000-0000-4000-8000-000000000111"
		releaseNodeID = "20000000-0000-4000-8000-000000000112"
		sourceID      = "30000000-0000-4000-8000-000000000111"
		releaseTaskID = "30000000-0000-4000-8000-000000000112"
		oldUser       = "40000000-0000-4000-8000-000000000111"
	)
	now := time.Now().UTC()

	expectDevIntegrationNode(mock, devNodeID)
	mock.ExpectQuery(`(?s)SELECT wi\.id, wi\.requirement_id.*phase_order.*rn_src\.id::text = \$5`).
		WithArgs(requirementID, oldUser, sourceID, devNodeID, devNodeID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "requirement_node_id", "work_item_type", "title",
			"description", "status", "release_tag", "assignee_user_id", "node_title",
		}).AddRow(
			releaseTaskID, requirementID, releaseNodeID, "requirement", "发布",
			"", "pending", "SERVER", oldUser, "生产发布",
		))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(releaseTaskID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			releaseTaskID, requirementID, releaseNodeID, nil, "requirement", "发布", "", oldUser,
			"pending", "SERVER", nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).
		WithArgs(releaseTaskID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).
		WithArgs(releaseTaskID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = \$1, updated_at = \$2 WHERE id = \$3`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), releaseTaskID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id FROM work_items`).
		WithArgs(releaseTaskID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`select count\(\*\) from "public"\."work_items" wi where wi\.requirement_node_id = \$1 and wi\.deleted_at is null and wi\.work_item_type <> 'review' and wi\.status <> 'completed'`).
		WithArgs(releaseNodeID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`select count\(\*\) from "public"\."work_items" wi where wi\.deleted_at is null`).
		WithArgs(releaseNodeID, "review").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`select .* from "public"\."requirement_nodes" where id = \$1 limit 1`).
		WithArgs(releaseNodeID).
		WillReturnRows(linkageNodeTestRows().AddRow(
			releaseNodeID, requirementID, "phase-release", "role-dev", nil, nil,
			"release_1", "生产发布", nil, "TASK", "active", 1, false, false,
			nil, "", "", nil, nil, nil, nil, nil, now, now, nil, nil, nil, "{}", nil, nil,
		))
	mock.ExpectQuery(`select count\(\*\) from "public"\."work_items" wi where wi\.deleted_at is null`).
		WithArgs(releaseNodeID, "review", "in_progress").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	err := service.cascadeDevIntegrationDelete(&model.WorkItems{
		Id: sourceID, RequirementId: requirementID, RequirementNodeId: devNodeID,
		WorkItemType: "requirement", Title: "开发联调", Status: "pending",
		AssigneeUserId: sql.NullString{String: oldUser, Valid: true},
	})
	if err != nil {
		t.Fatalf("cascade delete: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("delete cascade expectations: %v", err)
	}
}

func TestDevIntegrationDeleteStopsWhenFollowingTaskIsCompleted(t *testing.T) {
	service, mock, cleanup := newDevFollowService(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000121"
		devNodeID     = "20000000-0000-4000-8000-000000000121"
		releaseNodeID = "20000000-0000-4000-8000-000000000122"
		sourceID      = "30000000-0000-4000-8000-000000000121"
		releaseTaskID = "30000000-0000-4000-8000-000000000122"
		oldUser       = "40000000-0000-4000-8000-000000000121"
	)
	now := time.Now().UTC()

	expectDevIntegrationNode(mock, devNodeID)
	mock.ExpectQuery(`(?s)SELECT wi\.id, wi\.requirement_id.*phase_order.*rn_src\.id::text = \$5`).
		WithArgs(requirementID, oldUser, sourceID, devNodeID, devNodeID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "requirement_node_id", "work_item_type", "title",
			"description", "status", "release_tag", "assignee_user_id", "node_title",
		}).AddRow(
			releaseTaskID, requirementID, releaseNodeID, "requirement", "发布",
			"", "completed", "", oldUser, "生产发布",
		))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(releaseTaskID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			releaseTaskID, requirementID, releaseNodeID, nil, "requirement", "发布", "", oldUser,
			"completed", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))

	err := service.cascadeDevIntegrationDelete(&model.WorkItems{
		Id: sourceID, RequirementId: requirementID, RequirementNodeId: devNodeID,
		WorkItemType: "requirement", Title: "开发联调", Status: "pending",
		AssigneeUserId: sql.NullString{String: oldUser, Valid: true},
	})
	if err == nil || !strings.Contains(err.Error(), "已完成的工作项不允许删除") {
		t.Fatalf("completed follower should block delete, err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("completed follower should not be deleted: %v", err)
	}
}

type devDeletionItems struct{ fakeWorkItemsModel }

func (m *devDeletionItems) SoftDelete(_ context.Context, id string) error {
	delete(m.store, id)
	return nil
}

func TestDeletePostCompletionDevTask(t *testing.T) {
	service, mock, cleanup := newDevFollowService(t)
	defer cleanup()
	const assignee = "developer"
	service.ctx = context.WithValue(service.ctx, ctxkey.UserIDKey, assignee)
	completedAt := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	node := &model.RequirementNodes{Id: "dev", RequirementId: "req", Title: "开发联调", Status: "done",
		CompletedAt: sql.NullTime{Time: completedAt, Valid: true}}
	service.svcCtx.RequirementNodesModel = &replacementTaskNodes{rows: map[string][]*model.RequirementNodes{"req": {node}}}
	items := &devDeletionItems{fakeWorkItemsModel{store: map[string]*model.WorkItems{}}}
	service.svcCtx.WorkItemsModel = items
	for _, task := range []struct {
		id, node, status string
		offset           time.Duration
	}{
		{"added-1", "dev", "pending", time.Hour},
		{"added-2", "dev", "in_progress", 2 * time.Hour},
		{"original", "dev", "pending", -time.Hour},
		{"at-completion", "dev", "pending", 0},
		{"release", "release-node", "completed", -time.Hour},
	} {
		items.store[task.id] = &model.WorkItems{Id: task.id, RequirementId: "req", RequirementNodeId: task.node,
			WorkItemType: "requirement", Status: task.status, CreatedAt: completedAt.Add(task.offset),
			AssigneeUserId: sql.NullString{String: assignee, Valid: true}}
	}
	for _, id := range []string{"added-1", "added-2", "original", "at-completion"} {
		for _, table := range []string{"task_artifacts", "requirement_assets"} {
			mock.ExpectQuery(`SELECT COUNT\(\*\) FROM ` + table).WithArgs(id).
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		}
		if id == "original" || id == "at-completion" {
			expectDevIntegrationNode(mock, "dev")
			mock.ExpectQuery(`(?s)SELECT wi\.id, wi\.requirement_id.*phase_order`).
				WithArgs("req", assignee, id, "dev", "dev").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("release", "completed"))
			err := service.Delete(id)
			if err == nil || !strings.Contains(err.Error(), "已完成的工作项不允许删除") || items.store[id] == nil {
				t.Fatalf("original task %s must be retained, err=%v", id, err)
			}
		} else {
			mock.ExpectQuery(`SELECT id FROM work_items`).WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			if err := service.Delete(id); err != nil {
				t.Fatalf("delete %s: %v", id, err)
			}
			if items.store[id] != nil || node.Status != "done" || !node.CompletedAt.Time.Equal(completedAt) {
				t.Fatalf("deleting %s must remove only the added task and preserve node completion", id)
			}
		}
	}
	if release := items.store["release"]; release == nil || release.Status != "completed" || release.DeletedAt.Valid {
		t.Fatal("completed release task must be preserved")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNonDevNodeTaskDoesNotTouchFollowingTasks(t *testing.T) {
	service, mock, cleanup := newDevFollowService(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000131"
		nodeID        = "20000000-0000-4000-8000-000000000131"
		sourceID      = "30000000-0000-4000-8000-000000000131"
		userID        = "40000000-0000-4000-8000-000000000131"
	)
	mock.ExpectQuery(`SELECT title FROM requirement_nodes WHERE id::text = \$1`).
		WithArgs(nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"title"}).AddRow("测试验证"))
	mock.ExpectQuery(`SELECT title FROM requirement_nodes WHERE id::text = \$1`).
		WithArgs(nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"title"}).AddRow("测试验证"))

	source := &model.WorkItems{
		Id: sourceID, RequirementId: requirementID, RequirementNodeId: nodeID,
		WorkItemType: "requirement", Title: "测试验证", Status: "pending",
		AssigneeUserId: sql.NullString{String: userID, Valid: true},
	}
	if err := service.cascadeDevIntegrationAssignee(source, "40000000-0000-4000-8000-000000000132"); err != nil {
		t.Fatalf("assignee cascade: %v", err)
	}
	if err := service.cascadeDevIntegrationDelete(source); err != nil {
		t.Fatalf("delete cascade: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("non-dev node should not query followers: %v", err)
	}
}

func newDevFollowService(t *testing.T) (*WorkItemService, sqlmock.Sqlmock, func()) {
	t.Helper()
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	logic.svcCtx.Config = *testReleaseTagConfig()
	// 级联单测不覆盖需求可编辑校验，避免把 requirements 全列查询卷进期望。
	logic.svcCtx.RequirementsModel = nil
	service := NewWorkItemService(logic.ctx, logic.svcCtx)
	service.afterCommit = logic.afterCommit
	service.webhookInTransaction = true
	return service, mock, cleanup
}

func expectDevIntegrationNode(mock sqlmock.Sqlmock, nodeID string) {
	mock.ExpectQuery(`SELECT title FROM requirement_nodes WHERE id::text = \$1`).
		WithArgs(nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"title"}).AddRow("开发联调"))
}
