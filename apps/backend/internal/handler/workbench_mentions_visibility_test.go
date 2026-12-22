package handler

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type batchRequirementsModel struct {
	model.RequirementsModel
	rows           map[string]*model.Requirements
	findByIDsCalls int
	spaceCalls     int
}

func (m *batchRequirementsModel) FindByIDs(_ context.Context, ids []string) ([]*model.Requirements, error) {
	m.findByIDsCalls++
	result := make([]*model.Requirements, 0, len(ids))
	for _, id := range ids {
		if row := m.rows[id]; row != nil {
			result = append(result, row)
		}
	}
	return result, nil
}

func (m *batchRequirementsModel) GetSpaceIDsByRequirementIDs(_ context.Context, _ []string) (map[string]string, error) {
	m.spaceCalls++
	return map[string]string{}, nil
}

type batchWorkItemsModel struct {
	model.WorkItemsModel
	rows           map[string]*model.WorkItems
	findByIDsCalls int
}

func (m *batchWorkItemsModel) FindByIDs(_ context.Context, ids []string) ([]*model.WorkItems, error) {
	m.findByIDsCalls++
	result := make([]*model.WorkItems, 0, len(ids))
	for _, id := range ids {
		if row := m.rows[id]; row != nil {
			result = append(result, row)
		}
	}
	return result, nil
}

type batchProjectsModel struct {
	model.ProjectsModel
	rows           map[string]*model.Projects
	findByIDsCalls int
}

func (m *batchProjectsModel) FindByIDs(_ context.Context, ids []string) ([]*model.Projects, error) {
	m.findByIDsCalls++
	result := make([]*model.Projects, 0, len(ids))
	for _, id := range ids {
		if row := m.rows[id]; row != nil {
			result = append(result, row)
		}
	}
	return result, nil
}

type batchBugsModel struct {
	model.BugsModel
	rows           map[string]*model.Bugs
	findByIDsCalls int
}

func (m *batchBugsModel) FindByIDs(_ context.Context, ids []string) ([]*model.Bugs, error) {
	m.findByIDsCalls++
	result := make([]*model.Bugs, 0, len(ids))
	for _, id := range ids {
		if row := m.rows[id]; row != nil {
			result = append(result, row)
		}
	}
	return result, nil
}

func TestFilterWorkbenchMentionsByVisibleRequirement(t *testing.T) {
	response := &workbench.MentionsResponse{List: []workbench.MentionDTO{
		{ID: "visible", RequirementID: "req-visible", Read: false},
		{ID: "hidden", RequirementID: "req-hidden", Read: false},
		{ID: "read", RequirementID: "req-visible", Read: true},
	}, UnreadCount: 2}
	filterWorkbenchMentions(response, map[string]bool{"req-visible": true})
	if len(response.List) != 2 || response.UnreadCount != 1 {
		t.Fatalf("filtered response=%#v", response)
	}
}

func TestMergeActivityMentionsUsesBatchHydration(t *testing.T) {
	response := &workbench.MentionsResponse{List: []workbench.MentionDTO{}}
	mergeActivityMentions(response, []logic.ActivityMentionInboxItem{{
		ID: "activity-1", ParentItemID: "comment-parent", ObjectType: "requirement", ObjectID: "req-1", Content: "请确认", OccurredAt: time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC), AuthorID: "user-1", AuthorName: "Black",
	}}, map[string]bool{activityMentionObjectKey("requirement", "req-1"): true}, map[string]activityMentionHydration{
		activityMentionObjectKey("requirement", "req-1"): {ObjectType: "requirement", ObjectID: "req-1", ObjectTitle: "支付能力升级", ObjectNo: "REQ-1", RequirementID: "req-1", RequirementTitle: "支付能力升级", ContextLabel: "交易中台"},
	})
	if len(response.List) != 1 || response.List[0].ObjectType != "requirement" || response.List[0].ObjectTitle != "支付能力升级" || response.List[0].ContextLabel != "交易中台" || response.List[0].ParentCommentID != "comment-parent" {
		t.Fatalf("merged response=%#v", response)
	}
}

func TestMergeActivityMentionsKeepsBugIdentity(t *testing.T) {
	response := &workbench.MentionsResponse{List: []workbench.MentionDTO{}}
	key := activityMentionObjectKey("bug", "bug-1")
	mergeActivityMentions(response, []logic.ActivityMentionInboxItem{{
		ID: "bug-mention", ObjectType: "bug", ObjectID: "bug-1", Content: "请处理", OccurredAt: time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC), AuthorID: "user-2", AuthorName: "Ann",
	}}, map[string]bool{key: true}, map[string]activityMentionHydration{
		key: {ObjectType: "bug", ObjectID: "bug-1", ObjectTitle: "登录失败", ObjectNo: "BUG-1270", RequirementID: "req-1", RequirementTitle: "登录能力升级"},
	})
	if len(response.List) != 1 || response.List[0].ObjectType != "bug" || response.List[0].ObjectID != "bug-1" || response.List[0].ObjectNo != "BUG-1270" {
		t.Fatalf("merged bug response=%#v", response)
	}
}

func TestMergeActivityMentionsKeepsTaskAndProjectIdentity(t *testing.T) {
	response := &workbench.MentionsResponse{List: []workbench.MentionDTO{}}
	taskKey := activityMentionObjectKey("task", "task-1")
	projectKey := activityMentionObjectKey("project", "project-1")
	mergeActivityMentions(response, []logic.ActivityMentionInboxItem{
		{ID: "task-mention", ObjectType: "task", ObjectID: "task-1", Content: "请确认任务", OccurredAt: time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC)},
		{ID: "project-mention", ObjectType: "project", ObjectID: "project-1", Content: "请确认项目", OccurredAt: time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC)},
	}, map[string]bool{taskKey: true, projectKey: true}, map[string]activityMentionHydration{
		taskKey:    {ObjectType: "task", ObjectID: "task-1", ObjectTitle: "联调支付接口", RequirementID: "req-1", RequirementTitle: "支付升级"},
		projectKey: {ObjectType: "project", ObjectID: "project-1", ObjectTitle: "交易中台", ObjectNo: "TRADE"},
	})
	if len(response.List) != 2 || response.List[0].ObjectType != "task" || response.List[0].ObjectID != "task-1" || response.List[1].ObjectType != "project" || response.List[1].ObjectNo != "TRADE" {
		t.Fatalf("merged response=%#v", response)
	}
}

func TestMergeAvailableActivityMentionsKeepsPostgresMessagesWhenMongoFails(t *testing.T) {
	response := &workbench.MentionsResponse{List: []workbench.MentionDTO{{
		ID: "postgres-mention", RequirementID: "req-1", Content: "已有需求评论",
	}}, UnreadCount: 1}

	err := mergeAvailableActivityMentions(context.Background(), nil, response, nil, errors.New("mongo connection reset"), workbenchMentionsQuery{}, nil)
	if err != nil {
		t.Fatalf("mergeAvailableActivityMentions() error = %v", err)
	}
	if len(response.List) != 1 || response.List[0].ID != "postgres-mention" || response.UnreadCount != 1 {
		t.Fatalf("postgres response changed during mongo fallback: %#v", response)
	}
}

func TestMergeAvailableActivityMentionsPagesPostgresMessagesWhenMongoFails(t *testing.T) {
	response := &workbench.MentionsResponse{List: []workbench.MentionDTO{
		{ID: "newer", RequirementID: "req-1", At: "2026-10-30T08:00:00Z"},
		{ID: "older", RequirementID: "req-1", At: "2026-10-30T07:00:00Z"},
	}}

	err := mergeAvailableActivityMentions(context.Background(), nil, response, nil, errors.New("mongo connection reset"), workbenchMentionsQuery{Limit: 1}, nil)
	if err != nil {
		t.Fatalf("mergeAvailableActivityMentions() error = %v", err)
	}
	if len(response.List) != 1 || response.List[0].ID != "newer" || !response.HasMore || response.NextCursor == "" || response.UnreadCount != 2 {
		t.Fatalf("paged postgres fallback=%#v", response)
	}
}

func TestLoadActivityMentionHydrationOmitsExcludedSpaces(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	requirements := &batchRequirementsModel{rows: map[string]*model.Requirements{
		"req-excluded": {Id: "req-excluded", Title: "生产测试需求", ProjectId: sql.NullString{String: "project-excluded", Valid: true}},
	}}
	projects := &batchProjectsModel{rows: map[string]*model.Projects{
		"project-excluded": {Id: "project-excluded", Name: "生产测试项目"},
	}}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, space_id FROM "projects" WHERE id IN ($1) AND deleted_at IS NULL`)).
		WithArgs("project-excluded").
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id"}).AddRow("project-excluded", "space-excluded"))

	svcCtx := &svc.ServiceContext{
		Config:    config.Config{Workbench: config.WorkbenchConf{ExcludedSpaceIDs: []string{"space-excluded"}}},
		DefaultDB: gormDB,
		ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
			ProjectsModel:     projects,
		},
	}
	key := activityMentionObjectKey("requirement", "req-excluded")
	hydration, err := loadActivityMentionHydration(context.Background(), svcCtx, []logic.ActivityMentionInboxItem{{
		ID: "mention-excluded", ObjectType: "requirement", ObjectID: "req-excluded",
	}}, map[string]bool{key: true})
	if err != nil {
		t.Fatalf("loadActivityMentionHydration() error = %v", err)
	}
	if _, exists := hydration[key]; exists {
		t.Fatalf("excluded-space mention remained in hydration: %#v", hydration[key])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestVisibleWorkbenchActivityObjectsUsesOneBatchLoadPerObjectType(t *testing.T) {
	requirements := &batchRequirementsModel{rows: map[string]*model.Requirements{
		"req-1": {Id: "req-1", BusinessId: sql.NullString{String: "biz-1", Valid: true}},
	}}
	workItems := &batchWorkItemsModel{rows: map[string]*model.WorkItems{
		"task-1": {Id: "task-1", RequirementId: "req-1", AssigneeUserId: sql.NullString{String: "user-1", Valid: true}},
	}}
	projects := &batchProjectsModel{rows: map[string]*model.Projects{
		"project-1": {Id: "project-1", OwnerUserId: sql.NullString{String: "user-1", Valid: true}},
	}}
	bugs := &batchBugsModel{rows: map[string]*model.Bugs{
		"bug-1": {Id: "bug-1", PrimaryBusinessId: "biz-1"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"biz-1"},
		"authorized_space_ids":    []string{},
	})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements,
		WorkItemsModel:    workItems,
		ProjectsModel:     projects,
		BugsModel:         bugs,
	}}
	items := []logic.ActivityMentionInboxItem{
		{ObjectType: "requirement", ObjectID: "req-1"},
		{ObjectType: "requirement", ObjectID: "req-1"},
		{ObjectType: "task", ObjectID: "task-1"},
		{ObjectType: "project", ObjectID: "project-1"},
		{ObjectType: "bug", ObjectID: "bug-1"},
	}

	visible, err := visibleWorkbenchActivityObjects(ctx, svcCtx, items)
	if err != nil {
		t.Fatalf("visibleWorkbenchActivityObjects() error = %v", err)
	}
	for _, item := range items {
		if !visible[activityMentionObjectKey(item.ObjectType, item.ObjectID)] {
			t.Fatalf("expected %s/%s to be visible: %#v", item.ObjectType, item.ObjectID, visible)
		}
	}
	if requirements.findByIDsCalls != 1 || workItems.findByIDsCalls != 1 || projects.findByIDsCalls != 1 || bugs.findByIDsCalls != 1 {
		t.Fatalf("expected one batch load per type, got requirements=%d tasks=%d projects=%d bugs=%d",
			requirements.findByIDsCalls, workItems.findByIDsCalls, projects.findByIDsCalls, bugs.findByIDsCalls)
	}
}

func TestVisibleWorkbenchRequirementIDsBatchesParticipationQueries(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	requirements := &batchRequirementsModel{rows: map[string]*model.Requirements{
		"req-1": {Id: "req-1"},
		"req-2": {Id: "req-2"},
	}}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT requirement_id FROM "work_items" WHERE requirement_id IN ($1,$2) AND assignee_user_id = $3 AND deleted_at IS NULL`)).
		WithArgs("req-1", "req-2", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req-1"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT rn.requirement_id FROM requirement_node_members AS rnm JOIN requirement_nodes AS rn ON rn.id = rnm.requirement_node_id AND rn.deleted_at IS NULL WHERE rn.requirement_id IN ($1,$2) AND rnm.user_id = $3 AND rnm.deleted_at IS NULL`)).
		WithArgs("req-1", "req-2", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req-2"))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")

	visible, err := visibleWorkbenchRequirementIDs(ctx, &svc.ServiceContext{
		DefaultDB: gormDB,
		ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
		},
	}, []string{"req-1", "req-2", "req-1"})
	if err != nil {
		t.Fatalf("visibleWorkbenchRequirementIDs() error = %v", err)
	}
	if !visible["req-1"] || !visible["req-2"] {
		t.Fatalf("expected both batched participation paths to be visible: %#v", visible)
	}
	if requirements.findByIDsCalls != 1 {
		t.Fatalf("expected one requirement batch load, got %d", requirements.findByIDsCalls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}
