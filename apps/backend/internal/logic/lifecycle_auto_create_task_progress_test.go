package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type autoCreateTaskProgressNodesModel struct {
	model.RequirementNodesModel
	node *model.RequirementNodes
}

func (m *autoCreateTaskProgressNodesModel) FindByRequirement(context.Context, string) ([]*model.RequirementNodes, error) {
	return []*model.RequirementNodes{m.node}, nil
}

func (m *autoCreateTaskProgressNodesModel) FindOne(context.Context, string) (*model.RequirementNodes, error) {
	return m.node, nil
}

type autoCreateTaskProgressRolesModel struct {
	model.RolesModel
	role *model.Roles
}

func (m *autoCreateTaskProgressRolesModel) FindOneByRoleKey(context.Context, string) (*model.Roles, error) {
	return m.role, nil
}

func (m *autoCreateTaskProgressRolesModel) FindOne(context.Context, string) (*model.Roles, error) {
	return m.role, nil
}

type autoCreateQualityRuleRolesModel struct {
	model.RolesModel
	rolesByKey map[string]*model.Roles
	rolesByID  map[string]*model.Roles
}

func (m *autoCreateQualityRuleRolesModel) FindOneByRoleKey(_ context.Context, key string) (*model.Roles, error) {
	if role := m.rolesByKey[key]; role != nil {
		return role, nil
	}
	return nil, model.ErrNotFound
}

func (m *autoCreateQualityRuleRolesModel) FindOne(_ context.Context, id string) (*model.Roles, error) {
	if role := m.rolesByID[id]; role != nil {
		return role, nil
	}
	return nil, model.ErrNotFound
}

type autoCreateTaskProgressWorkItemsModel struct {
	model.WorkItemsModel
	inserted      []*model.WorkItems
	qualityReview *model.WorkItems
}

func (m *autoCreateTaskProgressWorkItemsModel) FindByNodeAndAssignee(context.Context, string, string) (*model.WorkItems, error) {
	return nil, nil
}

func (m *autoCreateTaskProgressWorkItemsModel) FindOne(context.Context, string) (*model.WorkItems, error) {
	return nil, model.ErrNotFound
}

func (m *autoCreateTaskProgressWorkItemsModel) Insert(_ context.Context, item *model.WorkItems) (sql.Result, error) {
	m.inserted = append(m.inserted, item)
	return sqlmock.NewResult(1, 1), nil
}

func (m *autoCreateTaskProgressWorkItemsModel) FindReviewBySource(context.Context, string) (*model.WorkItems, error) {
	if m.qualityReview == nil {
		return nil, model.ErrNotFound
	}
	return m.qualityReview, nil
}

type autoCreateTaskProgressPublisher struct{}

func (*autoCreateTaskProgressPublisher) Publish(context.Context, []byte, []byte, string) error {
	return nil
}

func (*autoCreateTaskProgressPublisher) Close() error { return nil }

func TestAutoCreateWorkItemsQueuesInitialTaskProgressCalculation(t *testing.T) {
	const (
		requirementID = "10000000-0000-4000-8000-000000000001"
		nodeID        = "20000000-0000-4000-8000-000000000001"
		roleID        = "30000000-0000-4000-8000-000000000001"
		userID        = "40000000-0000-4000-8000-000000000001"
		spaceID       = "50000000-0000-4000-8000-000000000001"
	)

	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	node := &model.RequirementNodes{
		Id: nodeID, RequirementId: requirementID, RoleId: roleID,
		NodeCode: review.QualityNodeCode, Title: "需求设计",
		DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"pd-design","title":"产品方案设计","roleId":"30000000-0000-4000-8000-000000000001","taskKind":"delivery"}]`, Valid: true},
	}
	workItems := &autoCreateTaskProgressWorkItemsModel{}
	progress := taskprogress.NewService(gormDB, nil)
	progress.EnableTriggers()
	progress.SetWorkers(taskprogress.NewTriggerWorker(gormDB, &autoCreateTaskProgressPublisher{}, time.Second), nil)
	svcCtx := &svc.ServiceContext{
		DefaultDB: gormDB,
		ModelStores: svc.ModelStores{
			RequirementNodesModel: &autoCreateTaskProgressNodesModel{node: node},
			RolesModel:            &autoCreateTaskProgressRolesModel{role: &model.Roles{Id: roleID, RoleKey: "PD"}},
			WorkItemsModel:        workItems,
		},
		TaskProgress: progress,
	}

	workItemID := templaterules.TaskID(nodeID, "pd-design", userID)
	mock.ExpectQuery(`(?s)SELECT p\.space_id::text.*FROM work_items wi`).
		WithArgs(workItemID).
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).
			AddRow(spaceID, workItemID, requirementID))

	created, err := NewLifecycleAPILogic(context.Background(), svcCtx).autoCreateWorkItems(requirementID, []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "PD",
		Users:   []string{userID},
	}})
	if err != nil {
		t.Fatalf("autoCreateWorkItems: %v", err)
	}
	if len(created) != 1 || len(workItems.inserted) != 2 || workItems.inserted[0].Id != workItemID ||
		workItems.inserted[1].WorkItemType != review.WorkItemTypeReview {
		t.Fatalf("created=%#v inserted=%#v", created, workItems.inserted)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("only the ordinary work item should have an initial TaskProgress trigger: %v", err)
	}
}

func TestAutoCreateUIRuleTaskDoesNotCreateQualityReview(t *testing.T) {
	const (
		requirementID = "10000000-0000-4000-8000-000000000011"
		nodeID        = "20000000-0000-4000-8000-000000000011"
		pdRoleID      = "30000000-0000-4000-8000-000000000011"
		uiRoleID      = "30000000-0000-4000-8000-000000000012"
		userID        = "40000000-0000-4000-8000-000000000011"
		spaceID       = "50000000-0000-4000-8000-000000000011"
	)

	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	node := &model.RequirementNodes{
		Id: nodeID, RequirementId: requirementID, RoleId: pdRoleID,
		NodeCode: review.QualityNodeCode, Title: "需求设计",
		DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"ui-design","title":"UI设计","roleId":"30000000-0000-4000-8000-000000000012","taskKind":"delivery"}]`, Valid: true},
	}
	workItems := &autoCreateTaskProgressWorkItemsModel{}
	progress := taskprogress.NewService(gormDB, nil)
	progress.EnableTriggers()
	progress.SetWorkers(taskprogress.NewTriggerWorker(gormDB, &autoCreateTaskProgressPublisher{}, time.Second), nil)
	roles := &autoCreateQualityRuleRolesModel{
		rolesByKey: map[string]*model.Roles{"UI": {Id: uiRoleID, RoleKey: "UI"}},
		rolesByID:  map[string]*model.Roles{uiRoleID: {Id: uiRoleID, RoleKey: "UI"}},
	}
	svcCtx := &svc.ServiceContext{
		DefaultDB: gormDB,
		ModelStores: svc.ModelStores{
			RequirementNodesModel: &autoCreateTaskProgressNodesModel{node: node},
			RolesModel:            roles,
			WorkItemsModel:        workItems,
		},
		TaskProgress: progress,
	}

	workItemID := templaterules.TaskID(nodeID, "ui-design", userID)
	mock.ExpectQuery(`(?s)SELECT p\.space_id::text.*FROM work_items wi`).
		WithArgs(workItemID).
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).
			AddRow(spaceID, workItemID, requirementID))

	created, err := NewLifecycleAPILogic(context.Background(), svcCtx).autoCreateWorkItems(requirementID, []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "UI",
		Users:   []string{userID},
	}})
	if err != nil {
		t.Fatalf("autoCreateWorkItems: %v", err)
	}
	if len(created) != 1 || len(workItems.inserted) != 1 || workItems.inserted[0].Title != "UI设计" {
		t.Fatalf("UI rule task must not create quality review: created=%#v inserted=%#v", created, workItems.inserted)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("only the UI work item should be persisted and queued: %v", err)
	}
}

func TestReviewWorkItemPatchDoesNotQueueTaskProgress(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	progress := taskprogress.NewService(gormDB, nil)
	progress.EnableTriggers()
	progress.SetWorkers(taskprogress.NewTriggerWorker(gormDB, &autoCreateTaskProgressPublisher{}, time.Second), nil)
	service := NewWorkItemService(context.Background(), &svc.ServiceContext{TaskProgress: progress})
	service.webhookInTransaction = true
	if err := service.enqueueTaskProgressPatch(&model.WorkItems{Id: "review-1", WorkItemType: review.WorkItemTypeReview}, []string{"STATUS"}); err != nil {
		t.Fatalf("review patch should not queue TaskProgress: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
