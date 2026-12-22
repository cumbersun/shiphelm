package logic

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestMissionArtifactListUnionsHumanAndAgentArtifacts(t *testing.T) {
	missionID := "11111111-1111-1111-1111-111111111111"
	artifactBindings := &fakeArtifactOwnerBindingStore{
		idsByOwner: map[string][]string{
			"mission:" + missionID: {"human-1"},
		},
	}
	taskBindings := &fakeTaskOwnerBindingStore{
		idsByOwner: map[string][]string{
			"mission:" + missionID: {"task-1"},
		},
	}
	artifacts := &fakeMissionTaskArtifactsModel{
		byID: map[string]*model.TaskArtifact{
			"human-1": {Id: "human-1", ArtifactType: "DRAFT", Title: sql.NullString{String: "人工文档", Valid: true}},
		},
		byTask: map[string][]*model.TaskArtifact{
			"task-1": {
				{Id: "agent-1", TaskId: sql.NullString{String: "task-1", Valid: true}, ArtifactType: "FINAL", Title: sql.NullString{String: "Agent产物", Valid: true}},
				{Id: "human-1", TaskId: sql.NullString{String: "task-1", Valid: true}, ArtifactType: "DRAFT", Title: sql.NullString{String: "重复物料", Valid: true}},
			},
		},
	}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			TaskArtifactsModel:        artifacts,
			ArtifactOwnerBindingModel: artifactBindings,
			TaskOwnerBindingModel:     taskBindings,
		},
	}

	resp, err := NewMissionArtifactService(adminMissionCtx(), svcCtx).List(missionID, types.ListMissionArtifactsQuery{})
	if err != nil {
		t.Fatalf("list mission artifacts: %v", err)
	}
	if resp == nil {
		t.Fatal("expected list response")
	}
	got := make([]string, 0, len(resp.Artifacts))
	for _, item := range resp.Artifacts {
		got = append(got, item.ArtifactID)
	}
	if len(got) != 2 {
		t.Fatalf("artifacts = %v, want 2 unique items (human + agent)", got)
	}
	if !containsAll(got, "human-1", "agent-1") {
		t.Fatalf("artifacts = %v, want human-1 and agent-1", got)
	}
}

func TestMissionArtifactPatchAllowsAgentArtifactViaTaskOwnerBinding(t *testing.T) {
	missionID := "11111111-1111-1111-1111-111111111111"
	artifactRepo := &fakeMissionArtifactRepo{
		record: repo.ArtifactRecord{
			ID:           "agent-1",
			TaskID:       "task-1",
			ArtifactType: "DRAFT",
			Format:       "markdown",
			ObjectKey:    "missions/agent-1.md",
		},
	}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{},
			TaskOwnerBindingModel: &fakeTaskOwnerBindingStore{
				exists: map[string]bool{"task-1:mission:" + missionID: true},
			},
		},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}

	allowNormalMissionArtifactWrite(t, svcCtx, missionID)
	_, err := NewMissionArtifactService(adminMissionCtx(), svcCtx).Patch(missionID, "agent-1", types.PatchArtifactRequest{
		Format:  "markdown",
		Content: "updated",
	})
	if err != nil {
		t.Fatalf("patch agent artifact: %v", err)
	}
	if !artifactRepo.replaceCalled {
		t.Fatal("expected ReplaceContent for agent artifact owned via task_owner_bindings")
	}
}

func TestMissionArtifactPatchRejectsUnboundArtifact(t *testing.T) {
	missionID := "11111111-1111-1111-1111-111111111111"
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{},
			TaskOwnerBindingModel:     &fakeTaskOwnerBindingStore{},
		},
		TaskArtifactRepo: &fakeMissionArtifactRepo{
			record: repo.ArtifactRecord{ID: "other-1", TaskID: "task-other", ArtifactType: "DRAFT", Format: "markdown"},
		},
		StorageClient: uploadTestStorageClient{},
	}

	allowNormalMissionArtifactWrite(t, svcCtx, missionID)
	_, err := NewMissionArtifactService(adminMissionCtx(), svcCtx).Patch(missionID, "other-1", types.PatchArtifactRequest{
		Format:  "markdown",
		Content: "updated",
	})
	if err == nil || !strings.Contains(err.Error(), ErrMissionPermissionDenied.Error()) {
		t.Fatalf("error = %v, want permission denied", err)
	}
}

func TestCreateMissionTaskWritesTaskOwnerBindingOnly(t *testing.T) {
	missionID := "11111111-1111-1111-1111-111111111111"
	inserter := &fakeMissionTaskInserter{}
	taskBindings := &fakeTaskOwnerBindingStore{}
	artifactBindings := &fakeArtifactOwnerBindingStore{}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			TaskOwnerBindingModel:     taskBindings,
			ArtifactOwnerBindingModel: artifactBindings,
		},
	}

	resp, err := NewMissionTaskService(adminMissionCtx(), svcCtx).withTaskInserter(inserter).Create(missionID, types.CreateMissionTaskRequest{
		Prompt: "run mission",
	})
	if err != nil {
		t.Fatalf("create mission task: %v", err)
	}
	if resp == nil || strings.TrimSpace(resp.Id) == "" {
		t.Fatal("expected created task id")
	}
	if inserter.inserted == nil {
		t.Fatal("expected INSERT requirement_tasks")
	}
	if inserter.inserted.RequirementId.Valid || strings.TrimSpace(inserter.inserted.RequirementId.String) != "" {
		t.Fatalf("requirement_id = %+v, want empty", inserter.inserted.RequirementId)
	}
	if inserter.inserted.WorkItemId.Valid || strings.TrimSpace(inserter.inserted.WorkItemId.String) != "" {
		t.Fatalf("work_item_id = %+v, want empty", inserter.inserted.WorkItemId)
	}
	if inserter.inserted.RequirementNodeId.Valid || strings.TrimSpace(inserter.inserted.RequirementNodeId.String) != "" {
		t.Fatalf("requirement_node_id = %+v, want empty", inserter.inserted.RequirementNodeId)
	}
	if len(artifactBindings.ensureCalls) != 0 {
		t.Fatalf("artifacts_owner_bindings writes = %d, want 0", len(artifactBindings.ensureCalls))
	}
	if len(taskBindings.ensureCalls) != 1 {
		t.Fatalf("task_owner_bindings writes = %d, want 1", len(taskBindings.ensureCalls))
	}
	call := taskBindings.ensureCalls[0]
	if call.taskID != resp.Id || call.ownerType != taskOwnerTypeMission || call.ownerID != missionID {
		t.Fatalf("task owner binding = %+v, want task=%s owner=mission/%s", call, resp.Id, missionID)
	}
}

func allowNormalMissionArtifactWrite(t *testing.T, service *svc.ServiceContext, missionID string) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT \* FROM "missions"`).WithArgs(missionID, 1).WillReturnRows(sqlmock.NewRows([]string{"id", "task_type", "status"}).AddRow(missionID, "normal", "pending"))
	service.MissionsModel = model.NewMissionModel(db)
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = sqlDB.Close()
	})
}

func adminMissionCtx() context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
}

func containsAll(got []string, want ...string) bool {
	set := make(map[string]struct{}, len(got))
	for _, item := range got {
		set[item] = struct{}{}
	}
	for _, item := range want {
		if _, ok := set[item]; !ok {
			return false
		}
	}
	return true
}

type fakeOwnerEnsureCall struct {
	id        string
	taskID    string
	ownerType string
	ownerID   string
}

type fakeArtifactOwnerBindingStore struct {
	idsByOwner  map[string][]string
	exists      map[string]bool
	byArtifact  map[string]*model.ArtifactOwnerBinding
	ensureCalls []fakeOwnerEnsureCall
}

func (m *fakeArtifactOwnerBindingStore) EnsureOwner(_ context.Context, artifactID, ownerType, ownerID, _ string) error {
	m.ensureCalls = append(m.ensureCalls, fakeOwnerEnsureCall{id: artifactID, ownerType: ownerType, ownerID: ownerID})
	return nil
}

func (m *fakeArtifactOwnerBindingStore) ExistsOwner(_ context.Context, artifactID, ownerType, ownerID string) (bool, error) {
	if m.exists == nil {
		return false, nil
	}
	return m.exists[artifactID+":"+ownerType+":"+ownerID], nil
}

func (m *fakeArtifactOwnerBindingStore) FindByArtifactID(_ context.Context, artifactID string) (*model.ArtifactOwnerBinding, error) {
	if m.byArtifact != nil {
		if row := m.byArtifact[strings.TrimSpace(artifactID)]; row != nil {
			return row, nil
		}
	}
	return nil, model.ErrArtifactOwnerBindingNotFound
}

func (m *fakeArtifactOwnerBindingStore) ListArtifactIDsByOwner(_ context.Context, ownerType, ownerID string) ([]string, error) {
	if m.idsByOwner == nil {
		return []string{}, nil
	}
	return append([]string(nil), m.idsByOwner[ownerType+":"+ownerID]...), nil
}

type fakeTaskOwnerBindingStore struct {
	idsByOwner  map[string][]string
	exists      map[string]bool
	byTaskID    map[string]*model.TaskOwnerBinding
	ensureCalls []fakeOwnerEnsureCall
}

func (m *fakeTaskOwnerBindingStore) EnsureOwner(_ context.Context, taskID, ownerType, ownerID, _ string) error {
	m.ensureCalls = append(m.ensureCalls, fakeOwnerEnsureCall{taskID: taskID, ownerType: ownerType, ownerID: ownerID})
	return nil
}

func (m *fakeTaskOwnerBindingStore) ExistsOwner(_ context.Context, taskID, ownerType, ownerID string) (bool, error) {
	if m.exists == nil {
		return false, nil
	}
	return m.exists[taskID+":"+ownerType+":"+ownerID], nil
}

func (m *fakeTaskOwnerBindingStore) FindByTaskID(_ context.Context, taskID string) (*model.TaskOwnerBinding, error) {
	if m.byTaskID != nil {
		if row := m.byTaskID[strings.TrimSpace(taskID)]; row != nil {
			return row, nil
		}
	}
	return nil, model.ErrTaskOwnerBindingNotFound
}

func (m *fakeTaskOwnerBindingStore) ListTaskIDsByOwner(_ context.Context, ownerType, ownerID string) ([]string, error) {
	if m.idsByOwner == nil {
		return []string{}, nil
	}
	return append([]string(nil), m.idsByOwner[ownerType+":"+ownerID]...), nil
}

type fakeMissionTaskArtifactsModel struct {
	byID   map[string]*model.TaskArtifact
	byTask map[string][]*model.TaskArtifact
}

func (*fakeMissionTaskArtifactsModel) Insert(context.Context, *model.TaskArtifact) error {
	return fmt.Errorf("unexpected Insert")
}
func (*fakeMissionTaskArtifactsModel) UpdateContent(context.Context, *model.TaskArtifact) error {
	return fmt.Errorf("unexpected UpdateContent")
}
func (*fakeMissionTaskArtifactsModel) SoftDelete(context.Context, string, string) error {
	return fmt.Errorf("unexpected SoftDelete")
}
func (*fakeMissionTaskArtifactsModel) FindOne(context.Context, string) (*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindOne")
}
func (m *fakeMissionTaskArtifactsModel) FindActiveByTask(_ context.Context, taskID string) ([]*model.TaskArtifact, error) {
	return append([]*model.TaskArtifact(nil), m.byTask[strings.TrimSpace(taskID)]...), nil
}
func (*fakeMissionTaskArtifactsModel) FindActiveByNode(context.Context, string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByNode")
}
func (m *fakeMissionTaskArtifactsModel) FindActiveByIDs(_ context.Context, ids []string) ([]*model.TaskArtifact, error) {
	out := make([]*model.TaskArtifact, 0, len(ids))
	for _, id := range ids {
		if row := m.byID[strings.TrimSpace(id)]; row != nil {
			out = append(out, row)
		}
	}
	return out, nil
}
func (*fakeMissionTaskArtifactsModel) FindActiveByTaskAndFileNames(context.Context, string, []string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByTaskAndFileNames")
}
func (*fakeMissionTaskArtifactsModel) FindActiveByWorkItemID(context.Context, string, string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByWorkItemID")
}
func (*fakeMissionTaskArtifactsModel) FindActiveByWorkItemIDs(context.Context, []string, string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByWorkItemIDs")
}
func (*fakeMissionTaskArtifactsModel) UpdateArtifactType(context.Context, string, string, string) error {
	return fmt.Errorf("unexpected UpdateArtifactType")
}
func (*fakeMissionTaskArtifactsModel) CountActiveByTaskAndIDs(context.Context, string, []string) (int, error) {
	return 0, fmt.Errorf("unexpected CountActiveByTaskAndIDs")
}

type fakeMissionArtifactRepo struct {
	record        repo.ArtifactRecord
	replaceCalled bool
}

func (*fakeMissionArtifactRepo) Create(context.Context, repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected Create")
}
func (r *fakeMissionArtifactRepo) ReplaceContent(_ context.Context, artifactID string, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	r.replaceCalled = true
	updated := r.record
	updated.ID = artifactID
	updated.Format = input.Format
	updated.UpdatedAt = time.Now().Unix()
	return updated, nil
}
func (*fakeMissionArtifactRepo) UpdateArtifactType(context.Context, string, string, string, ...repo.ArtifactWebhookContext) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected UpdateArtifactType")
}
func (*fakeMissionArtifactRepo) Delete(context.Context, string, string, ...repo.ArtifactWebhookContext) error {
	return fmt.Errorf("unexpected Delete")
}
func (r *fakeMissionArtifactRepo) Find(_ context.Context, artifactID string) (repo.ArtifactRecord, error) {
	if strings.TrimSpace(artifactID) != r.record.ID {
		return repo.ArtifactRecord{}, repo.ErrTaskNotFound
	}
	return r.record, nil
}
func (*fakeMissionArtifactRepo) ListByTask(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTask")
}
func (*fakeMissionArtifactRepo) ListByNode(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByNode")
}
func (r *fakeMissionArtifactRepo) ListByIDs(_ context.Context, ids []string) ([]repo.ArtifactRecord, error) {
	for _, id := range ids {
		if id == r.record.ID {
			return []repo.ArtifactRecord{r.record}, nil
		}
	}
	return nil, nil
}
func (*fakeMissionArtifactRepo) ListByTaskAndFileNames(context.Context, string, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTaskAndFileNames")
}
func (*fakeMissionArtifactRepo) ListByWorkItem(context.Context, string, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByWorkItem")
}
func (*fakeMissionArtifactRepo) CountActiveByTaskAndIDs(context.Context, string, []string) (int, error) {
	return 0, fmt.Errorf("unexpected CountActiveByTaskAndIDs")
}

type fakeMissionTaskInserter struct {
	inserted *model.RequirementTasks
}

func (f *fakeMissionTaskInserter) Insert(_ context.Context, data *model.RequirementTasks) (sql.Result, error) {
	copied := *data
	f.inserted = &copied
	return stubSQLResult{}, nil
}

type stubSQLResult struct{}

func (stubSQLResult) LastInsertId() (int64, error) { return 0, nil }
func (stubSQLResult) RowsAffected() (int64, error) { return 1, nil }
