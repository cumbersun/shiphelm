package logic

import (
	"context"
	"database/sql/driver"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newTaskLinkageQualityReviewTestLogic(t *testing.T) (*LifecycleAPILogic, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("open gorm: %v", err)
	}
	conn := sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB))
	svcCtx := &svc.ServiceContext{DefaultDB: gormDB}
	svcCtx.ModelStores = svc.NewModelStores(conn, gormDB)
	logic := NewLifecycleAPILogic(context.Background(), svcCtx)
	afterCommit := make([]func(*LifecycleAPILogic), 0)
	logic.afterCommit = &afterCommit
	return logic, mock, func() { _ = sqlDB.Close() }
}

func TestCreateTasksForUserCreatesQualityReviewForResearchSource(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	progress := taskprogress.NewService(logic.svcCtx.DefaultDB, nil)
	progress.EnableTriggers()
	progress.SetWorkers(taskprogress.NewTriggerWorker(logic.svcCtx.DefaultDB, &autoCreateTaskProgressPublisher{}, time.Second), nil)
	logic.svcCtx.TaskProgress = progress

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000001"
		userID        = "30000000-0000-4000-8000-000000000001"
	)
	now := time.Now().UTC()

	mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items" WHERE .*requirement_id = \$1.*requirement_node_id = \$2.*assignee_user_id = \$3`).
		WithArgs(requirementID, nodeID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`INSERT INTO work_items .*VALUES`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(`select .* from "public"\."requirement_nodes" where id = \$1 limit 1`).
		WithArgs(nodeID).
		WillReturnRows(linkageNodeTestRows().AddRow(
			nodeID, requirementID, "phase-1", "role-pd", nil, nil,
			review.QualityNodeCode, "需求方案设计", nil, "TASK", "pending", 1, false, false,
			nil, "", "", nil, nil, nil, nil, nil, now, now, nil, nil, nil, "{}", nil, nil,
		))
	mock.ExpectQuery(`select .* from "public"\."work_items" where source_work_item_id = \$1 and work_item_type = 'review' and deleted_at is null and extra #>> '\{review,reviewType\}' = 'REQUIREMENT_QUALITY_REVIEW' limit 1`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(linkageWorkItemTestRows())
	reviewInsertArgs := make([]driver.Value, 23)
	for i := range reviewInsertArgs {
		reviewInsertArgs[i] = sqlmock.AnyArg()
	}
	reviewInsertArgs[19] = nil
	reviewInsertArgs[20] = nil
	mock.ExpectExec(`insert into "public"\."work_items" .*values`).
		WithArgs(reviewInsertArgs...).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(`(?s)FROM work_items wi.*wi\.work_item_type = 'requirement' AND p\.space_id IS NOT NULL`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).
			AddRow("50000000-0000-4000-8000-000000000001", "40000000-0000-4000-8000-000000000001", requirementID))

	err := logic.createTasksForUser(requirementID, userID, "PD", []*model.RequirementNodes{{
		Id: nodeID, RequirementId: requirementID, NodeCode: review.QualityNodeCode,
		Title: "需求方案设计", Status: "pending",
	}})
	if err != nil {
		t.Fatalf("createTasksForUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("quality review should be persisted while only the ordinary task triggers TaskProgress: %v", err)
	}
}

func TestDeleteTasksForUserDeletesQualityReviewForResearchSource(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.RequirementsModel = nil

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000001"
		userID        = "30000000-0000-4000-8000-000000000001"
		sourceID      = "40000000-0000-4000-8000-000000000001"
		reviewID      = "50000000-0000-4000-8000-000000000001"
	)
	now := time.Now().UTC()

	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id FROM work_items wi`).
		WithArgs(requirementID, userID, nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id"}).AddRow(sourceID, nodeID))
	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id, rn\.node_code FROM work_items wi`).
		WithArgs(requirementID, userID, "PD").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id", "node_code"}))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(sourceID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			sourceID, requirementID, nodeID, nil, "requirement", "需求方案设计", "", userID,
			"pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).
		WithArgs(sourceID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).
		WithArgs(sourceID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT id FROM work_items[\s\S]*source_work_item_id = \$1`).
		WithArgs(sourceID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(reviewID))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = now\(\), updated_at = now\(\)[\s\S]*WHERE id = \$1`).
		WithArgs(reviewID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = \$1, updated_at = \$2 WHERE requirement_id = \$3 AND assignee_user_id = \$4 AND id IN \(\$5\)`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), requirementID, userID, sourceID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := logic.deleteTasksForUser(requirementID, userID, "PD", []*model.RequirementNodes{{
		Id: nodeID, RequirementId: requirementID, NodeCode: review.QualityNodeCode,
	}})
	if err != nil {
		t.Fatalf("deleteTasksForUser: %v", err)
	}
	if got := len(*logic.afterCommit); got != 2 {
		t.Fatalf("after-commit quality review cleanup callbacks = %d, want 2", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("quality review deletion expectations: %v", err)
	}
}

func TestCreateTasksForUserDoesNotCreateQualityReviewForOtherNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000002"
		userID        = "30000000-0000-4000-8000-000000000001"
	)

	mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items" WHERE .*requirement_id = \$1.*requirement_node_id = \$2.*assignee_user_id = \$3`).
		WithArgs(requirementID, nodeID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`INSERT INTO work_items .*VALUES`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := logic.createTasksForUser(requirementID, userID, "UI", []*model.RequirementNodes{{
		Id: nodeID, RequirementId: requirementID, NodeCode: "design_1",
		Title: "UI设计", Status: "pending",
	}})
	if err != nil {
		t.Fatalf("createTasksForUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("ordinary task persistence expectations: %v", err)
	}
}

func TestDeleteTasksForUserDoesNotDeleteQualityReviewForOtherNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.RequirementsModel = nil

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000002"
		userID        = "30000000-0000-4000-8000-000000000001"
		sourceID      = "40000000-0000-4000-8000-000000000002"
	)
	now := time.Now().UTC()

	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id FROM work_items wi`).
		WithArgs(requirementID, userID, nodeID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id"}).AddRow(sourceID, nodeID))
	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id, rn\.node_code FROM work_items wi`).
		WithArgs(requirementID, userID, "UI").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id", "node_code"}))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(sourceID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			sourceID, requirementID, nodeID, nil, "requirement", "UI设计", "", userID,
			"pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).
		WithArgs(sourceID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).
		WithArgs(sourceID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = \$1, updated_at = \$2 WHERE requirement_id = \$3 AND assignee_user_id = \$4 AND id IN \(\$5\)`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), requirementID, userID, sourceID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := logic.deleteTasksForUser(requirementID, userID, "UI", []*model.RequirementNodes{{
		Id: nodeID, RequirementId: requirementID, NodeCode: "design_1",
	}})
	if err != nil {
		t.Fatalf("deleteTasksForUser: %v", err)
	}
	if got := len(*logic.afterCommit); got != 1 {
		t.Fatalf("after-commit quality review cleanup callbacks = %d, want 1", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("ordinary task deletion expectations: %v", err)
	}
}

func TestDeleteTasksForUserDeletesManualTaskOnRuleNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.RequirementsModel = nil

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000001"
		userID        = "30000000-0000-4000-8000-000000000001"
		manualID      = "40000000-0000-4000-8000-000000000001"
	)
	now := time.Now().UTC()

	mock.ExpectQuery(`(?s)SELECT wi\.id, wi\.requirement_node_id, rn\.node_code FROM work_items wi.*upper\(trim\(r\.role_key\)\) = \$3.*wi\.source_task_rule_key IS NULL`).
		WithArgs(requirementID, userID, "QC").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id", "node_code"}).
			AddRow(manualID, nodeID, "test_1"))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(manualID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			manualID, requirementID, nodeID, nil, "requirement", "手动测试", "", userID,
			"pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).
		WithArgs(manualID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).
		WithArgs(manualID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = \$1, updated_at = \$2 WHERE requirement_id = \$3 AND assignee_user_id = \$4 AND id IN \(\$5\)`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), requirementID, userID, manualID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := logic.deleteTasksForUser(requirementID, userID, "QC", nil); err != nil {
		t.Fatalf("deleteTasksForUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("manual task on rule node should be deleted: %v", err)
	}
}

func TestDeleteTasksForUserDeletesManualQualityReviewSourceOnRuleNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.RequirementsModel = nil

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000001"
		userID        = "30000000-0000-4000-8000-000000000001"
		manualID      = "40000000-0000-4000-8000-000000000001"
		reviewID      = "50000000-0000-4000-8000-000000000001"
	)
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id, rn\.node_code FROM work_items wi`).
		WithArgs(requirementID, userID, "PD").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id", "node_code"}).
			AddRow(manualID, nodeID, review.QualityNodeCode))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(manualID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			manualID, requirementID, nodeID, nil, "requirement", "手动方案设计", "", userID,
			"pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).
		WithArgs(manualID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).
		WithArgs(manualID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT id FROM work_items[\s\S]*source_work_item_id = \$1`).
		WithArgs(manualID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(reviewID))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = now\(\), updated_at = now\(\)[\s\S]*WHERE id = \$1`).
		WithArgs(reviewID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE work_items SET deleted_at = \$1, updated_at = \$2 WHERE requirement_id = \$3 AND assignee_user_id = \$4 AND id IN \(\$5\)`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), requirementID, userID, manualID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := logic.deleteTasksForUser(requirementID, userID, "PD", nil); err != nil {
		t.Fatalf("deleteTasksForUser: %v", err)
	}
	if got := len(*logic.afterCommit); got != 2 {
		t.Fatalf("after-commit quality review cleanup callbacks = %d, want 2", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("manual quality review source should be deleted with its review: %v", err)
	}
}

func TestDeleteTasksForUserKeepsCompletedManualTaskOnRuleNode(t *testing.T) {
	logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
	defer cleanup()
	logic.svcCtx.RequirementsModel = nil

	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000001"
		userID        = "30000000-0000-4000-8000-000000000001"
		manualID      = "40000000-0000-4000-8000-000000000001"
	)
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT wi\.id, wi\.requirement_node_id, rn\.node_code FROM work_items wi`).
		WithArgs(requirementID, userID, "QC").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_node_id", "node_code"}).
			AddRow(manualID, nodeID, "test_1"))
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs(manualID).
		WillReturnRows(linkageWorkItemTestRows().AddRow(
			manualID, requirementID, nodeID, nil, "requirement", "手动测试", "", userID,
			"completed", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil,
		))

	if err := logic.deleteTasksForUser(requirementID, userID, "QC", nil); err == nil {
		t.Fatal("completed manual task should block member removal")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("completed manual task should not be deleted: %v", err)
	}
}

func requirementNodeTestRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "requirement_id", "requirement_phase_id", "role_id", "assignee_user_id", "skill_id",
		"node_code", "title", "description", "node_type", "status", "sort_order", "can_skip",
		"skip_task_generation", "prompt_template", "input_context", "output_summary", "planned_start_at",
		"planned_end_at", "estimate_days", "started_at", "completed_at", "created_at", "updated_at",
		"created_by", "updated_by", "deleted_at", "extra", "rollback_mark_type",
	})
}

func workItemTestRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "requirement_id", "requirement_node_id", "source_work_item_id", "work_item_type", "title",
		"description", "assignee_user_id", "status", "release_tag", "planned_start_at", "planned_end_at", "estimate_days",
		"started_at", "completed_at", "extra", "created_at", "updated_at", "created_by", "updated_by", "deleted_at",
	})
}

func linkageNodeTestRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "requirement_id", "requirement_phase_id", "role_id", "assignee_user_id", "skill_id",
		"node_code", "title", "description", "node_type", "status", "sort_order", "can_skip",
		"skip_task_generation", "prompt_template", "input_context", "output_summary", "planned_start_at",
		"planned_end_at", "estimate_days", "started_at", "completed_at", "created_at", "updated_at",
		"created_by", "updated_by", "deleted_at", "extra", "rollback_mark_type", "default_task_rules",
	})
}

func linkageWorkItemTestRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "requirement_id", "requirement_node_id", "source_work_item_id", "work_item_type", "title",
		"description", "assignee_user_id", "status", "release_tag", "planned_start_at", "planned_end_at", "estimate_days",
		"started_at", "completed_at", "extra", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "task_kind", "task_sub_type", "review_result", "source_task_rule_key",
	})
}
