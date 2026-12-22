package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func expectSyncReleasedDate(mock sqlmock.Sqlmock, requirementID string) {
	mock.ExpectExec(`UPDATE "public"\."requirements"[\s\S]*fe_expected_release_date = agg.fe_expected_release_date`).
		WithArgs(requirementID, "需求发布", "生产发布").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestCreateTasksForUserSetsReleaseTagOnReleaseNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.Config = *testReleaseTagConfig()

	const (
		requirementID = "10000000-0000-4000-8000-000000000011"
		nodeID        = "20000000-0000-4000-8000-000000000011"
		userID        = "30000000-0000-4000-8000-000000000011"
	)

	mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items" WHERE .*requirement_id = \$1.*requirement_node_id = \$2.*assignee_user_id = \$3`).
		WithArgs(requirementID, nodeID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`select r.id as role_id, r.role_key as role_key, r.name as role_name[\s\S]*user_roles[\s\S]*ur.user_id = \$1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name"}).AddRow("role-fe", "FE", "FE"))
	mock.ExpectExec(`INSERT INTO work_items \(id, requirement_id, requirement_node_id, work_item_type, title, assignee_user_id, status, extra, created_at, updated_at, release_tag\) VALUES`).
		WithArgs(sqlmock.AnyArg(), requirementID, nodeID, "requirement", "需求发布", userID, "pending", "{}", sqlmock.AnyArg(), sqlmock.AnyArg(), "FE").
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := logic.createTasksForUser(requirementID, userID, "DEV", []*model.RequirementNodes{{
		Id: nodeID, RequirementId: requirementID, NodeCode: "release_1",
		Title: "需求发布", Status: "pending",
	}})
	if err != nil {
		t.Fatalf("createTasksForUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("release tag insert expectations: %v", err)
	}
}

func TestCreateTasksForUserLeavesReleaseTagNullOnNonReleaseNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.Config = *testReleaseTagConfig()

	const (
		requirementID = "10000000-0000-4000-8000-000000000012"
		nodeID        = "20000000-0000-4000-8000-000000000012"
		userID        = "30000000-0000-4000-8000-000000000012"
	)

	mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items" WHERE .*requirement_id = \$1.*requirement_node_id = \$2.*assignee_user_id = \$3`).
		WithArgs(requirementID, nodeID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`INSERT INTO work_items \(id, requirement_id, requirement_node_id, work_item_type, title, assignee_user_id, status, extra, created_at, updated_at, release_tag\) VALUES`).
		WithArgs(sqlmock.AnyArg(), requirementID, nodeID, "requirement", "需求开发", userID, "pending", "{}", sqlmock.AnyArg(), sqlmock.AnyArg(), nil).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := logic.createTasksForUser(requirementID, userID, "FE", []*model.RequirementNodes{{
		Id: nodeID, RequirementId: requirementID, NodeCode: "dev_1",
		Title: "需求开发", Status: "pending",
	}})
	if err != nil {
		t.Fatalf("createTasksForUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("non-release insert expectations: %v", err)
	}
}

func TestSyncTasksFromMembersDeltaSyncsReleasedDateOnAdd(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.Config = *testReleaseTagConfig()

	const (
		requirementID = "10000000-0000-4000-8000-000000000013"
		nodeID        = "20000000-0000-4000-8000-000000000013"
		userID        = "30000000-0000-4000-8000-000000000013"
	)

	mock.ExpectQuery(`SELECT .*default_task_rules.*FROM requirement_nodes`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}))
	mock.ExpectQuery(`SELECT rn\.id as node_id, r\.role_key`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{
			"node_id", "role_key", "node_code", "title", "status", "requirement_id", "skip_task_generation",
		}).AddRow(nodeID, "DEV", "release_1", "需求发布", "pending", requirementID, false))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items" WHERE .*requirement_id = \$1.*requirement_node_id = \$2.*assignee_user_id = \$3`).
		WithArgs(requirementID, nodeID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`select r.id as role_id, r.role_key as role_key, r.name as role_name[\s\S]*user_roles[\s\S]*ur.user_id = \$1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "role_key", "role_name"}).AddRow("role-fe", "FE", "FE"))
	mock.ExpectExec(`INSERT INTO work_items .*VALUES`).
		WithArgs(sqlmock.AnyArg(), requirementID, nodeID, "requirement", "需求发布", userID, "pending", "{}", sqlmock.AnyArg(), sqlmock.AnyArg(), "FE").
		WillReturnResult(sqlmock.NewResult(1, 1))
	expectSyncReleasedDate(mock, requirementID)

	err := logic.syncTasksFromMembersDelta(requirementID, nil, []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "DEV", Users: []string{userID},
	}})
	if err != nil {
		t.Fatalf("syncTasksFromMembersDelta: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("add member sync expectations: %v", err)
	}
}

func TestSyncTasksFromMembersDeltaSyncsReleasedDateOnRemove(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000014"
		nodeID        = "20000000-0000-4000-8000-000000000014"
		userID        = "30000000-0000-4000-8000-000000000014"
	)

	mock.ExpectQuery(`SELECT .*default_task_rules.*FROM requirement_nodes`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}))
	mock.ExpectQuery(`SELECT rn\.id as node_id, r\.role_key`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{
			"node_id", "role_key", "node_code", "title", "status", "requirement_id", "skip_task_generation",
		}).AddRow(nodeID, "FE", "release_1", "需求发布", "pending", requirementID, false))
	mock.ExpectQuery(`SELECT COUNT\(\*\)[\s\S]*FROM work_items wi[\s\S]*JOIN requirement_nodes`).
		WithArgs(requirementID, "FE").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT rn\.id[\s\S]*FROM requirement_nodes rn[\s\S]*JOIN roles r`).
		WithArgs(requirementID, "FE").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id FROM work_items wi`).
		WithArgs(requirementID, userID, nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id"}))
	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id, rn\.node_code FROM work_items wi`).
		WithArgs(requirementID, userID, "FE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id", "node_code"}))
	expectSyncReleasedDate(mock, requirementID)

	err := logic.syncTasksFromMembersDelta(requirementID, []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "FE", Users: []string{userID},
	}}, nil)
	if err != nil {
		t.Fatalf("syncTasksFromMembersDelta: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("remove member sync expectations: %v", err)
	}
}

func TestSyncTasksFromMembersDeltaSkipsReleasedDateWhenUnchanged(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000015"
		nodeID        = "20000000-0000-4000-8000-000000000015"
		userID        = "30000000-0000-4000-8000-000000000015"
	)

	mock.ExpectQuery(`SELECT .*default_task_rules.*FROM requirement_nodes`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}))
	mock.ExpectQuery(`SELECT rn\.id as node_id, r\.role_key`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{
			"node_id", "role_key", "node_code", "title", "status", "requirement_id", "skip_task_generation",
		}).AddRow(nodeID, "FE", "release_1", "需求发布", "pending", requirementID, false))

	members := []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "FE", Users: []string{userID},
	}}
	err := logic.syncTasksFromMembersDelta(requirementID, members, members)
	if err != nil {
		t.Fatalf("syncTasksFromMembersDelta: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unchanged members should not rewrite released dates: %v", err)
	}
}
