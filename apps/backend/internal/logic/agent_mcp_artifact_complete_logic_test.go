package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// ---- 测试替身 ----

type completeStorage struct {
	storage.Client
	stat     storage.ObjectStat
	statErr  error
	statKeys []string
}

func (s *completeStorage) PresignPut(context.Context, storage.PresignPutInput) (storage.PreparedUpload, error) {
	return storage.PreparedUpload{}, errors.New("presign must not be called during complete")
}

func (s *completeStorage) StatObject(_ context.Context, key string) (storage.ObjectStat, error) {
	s.statKeys = append(s.statKeys, key)
	return s.stat, s.statErr
}

type completeStorageObjects struct {
	model.StorageObjectsModel
	object *model.StorageObject
}

func (m *completeStorageObjects) FindOne(_ context.Context, id string) (*model.StorageObject, error) {
	if m.object == nil || m.object.Id != id {
		return nil, model.ErrNotFound
	}
	return m.object, nil
}

// completeArtifactRepo 同时满足 TaskArtifactRepository 与 repo.ArtifactDraftRegistrar。
type completeArtifactRepo struct {
	repo.TaskArtifactRepository
	existing      *repo.ArtifactRecord
	createCalls   int
	dispatchCalls int
	createdInput  repo.CreateArtifactFromDraftInput
}

func (r *completeArtifactRepo) FindByStorageObjectID(context.Context, string) (repo.ArtifactRecord, error) {
	if r.existing == nil {
		return repo.ArtifactRecord{}, model.ErrNotFound
	}
	return *r.existing, nil
}

func (r *completeArtifactRepo) DispatchArtifactFileChange(context.Context, string) {
	r.dispatchCalls++
}

func (r *completeArtifactRepo) CreateFromDraftObject(
	_ context.Context, input repo.CreateArtifactFromDraftInput,
) (repo.ArtifactRecord, bool, error) {
	r.createCalls++
	r.createdInput = input
	record := repo.ArtifactRecord{
		ID:              "artifact-new",
		StorageObjectID: input.StorageObjectID,
		WorkItemID:      input.WorkItemID,
		ArtifactType:    input.ArtifactType,
		FileName:        input.FileName,
		Format:          input.Format,
		MimeType:        input.MimeType,
		SizeBytes:       input.SizeBytes,
		ChecksumSHA256:  input.ChecksumSHA256,
	}
	// 模拟真实实现：登记后再查就查得到，重放走 FindByStorageObjectID。
	r.existing = &record
	return record, true, nil
}

type completeRequirementTasks struct {
	model.RequirementTasksModel
}

func (m *completeRequirementTasks) FindList(
	context.Context, model.RequirementTasksFilter, int, int,
) ([]*model.RequirementTasks, error) {
	return nil, nil
}

// ---- 用例 ----

// REQ-3560 T15：完整成功链路——按后端绑定登记 Artifact，不读客户端重传的任何业务字段。
func TestCompleteAgentArtifactUploadRegistersArtifact(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "application/pdf"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "admin"))

	resp, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if err != nil {
		t.Fatalf("completeAgentArtifactUpload() error = %v", err)
	}
	if resp.Status != "succeeded" || !resp.OK {
		t.Fatalf("response = %+v, want succeeded", resp)
	}
	result, ok := resp.Result.(types.AgentArtifactUploadCompleteResponse)
	if !ok {
		t.Fatalf("result type = %T, want AgentArtifactUploadCompleteResponse", resp.Result)
	}
	if result.ArtifactID != "artifact-new" || result.StorageObjectID != "upload-1" {
		t.Fatalf("result = %+v", result)
	}
	if artifacts.createCalls != 1 {
		t.Fatalf("create calls = %d, want 1", artifacts.createCalls)
	}
	// 登记用的必须是 prepare 阶段写下的绑定值。
	created := artifacts.createdInput
	if created.WorkItemID != "work-1" || created.RequirementID != "req-1" || created.RequirementNodeID != "node-1" {
		t.Fatalf("binding not honoured: %+v", created)
	}
	if created.FileName != "report.pdf" || created.ArtifactType != "FINAL" || created.SizeBytes != 1048576 {
		t.Fatalf("binding not honoured: %+v", created)
	}
	// HEAD 必须打在落库的那个 object_key 上（含 BasePath 前缀）。
	if len(store.statKeys) != 1 || store.statKeys[0] != "codrive/artifacts/space-1/req-1/node-1/uploads/upload-1/report.pdf" {
		t.Fatalf("stat keys = %v", store.statKeys)
	}
}

// REQ-3560 T13：还没 PUT 就调 complete → UPLOAD_NOT_FOUND，且不得创建 Artifact。
func TestCompleteAgentArtifactUploadRejectsMissingObject(t *testing.T) {
	store := &completeStorage{statErr: storage.ErrObjectNotFound}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "admin"))

	_, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if !errors.Is(err, ErrAgentUploadNotFound) {
		t.Fatalf("error = %v, want ErrAgentUploadNotFound", err)
	}
	if artifacts.createCalls != 0 {
		t.Fatal("must not create an artifact when the object was never uploaded")
	}
}

// REQ-3560 T14：实际大小与声明不符 → UPLOAD_INTEGRITY_FAILED，不创建 Artifact。
// 直传绕过了 Backend 读取内容，这是唯一一次核对"传上来的到底是什么"。
func TestCompleteAgentArtifactUploadRejectsSizeMismatch(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 42, ContentType: "application/pdf"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "admin"))

	_, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if !errors.Is(err, ErrAgentUploadIntegrityFailed) {
		t.Fatalf("error = %v, want ErrAgentUploadIntegrityFailed", err)
	}
	if artifacts.createCalls != 0 {
		t.Fatal("must not create an artifact on integrity failure")
	}
}

// REQ-3560 T14 同族：内容类型与声明不符也算完整性失败。
func TestCompleteAgentArtifactUploadRejectsContentTypeMismatch(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "text/html"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "admin"))

	if _, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1"); !errors.Is(err, ErrAgentUploadIntegrityFailed) {
		t.Fatalf("error = %v, want ErrAgentUploadIntegrityFailed", err)
	}
}

// REQ-3560：对象存储缺省回 application/octet-stream 不构成"类型不符"，
// 否则所有没设 Content-Type 的桶都会误报完整性失败。
func TestCompleteAgentArtifactUploadToleratesGenericContentType(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "application/octet-stream"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "admin"))

	if _, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1"); err != nil {
		t.Fatalf("completeAgentArtifactUpload() error = %v", err)
	}
}

// REQ-3560 T16：重试返回同一条 Artifact，且不再重复创建。
func TestCompleteAgentArtifactUploadIsIdempotent(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "application/pdf"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "admin"))

	first, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if err != nil {
		t.Fatalf("first complete error = %v", err)
	}
	second, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-2")
	if err != nil {
		t.Fatalf("second complete error = %v", err)
	}
	if artifacts.createCalls != 1 {
		t.Fatalf("create calls = %d, want 1 — retry must not create a second artifact", artifacts.createCalls)
	}
	firstResult := first.Result.(types.AgentArtifactUploadCompleteResponse)
	secondResult := second.Result.(types.AgentArtifactUploadCompleteResponse)
	if firstResult.ArtifactID != secondResult.ArtifactID {
		t.Fatalf("artifact id changed on retry: %q vs %q", firstResult.ArtifactID, secondResult.ArtifactID)
	}
	if second.ActionID != "act-2" {
		t.Fatalf("action id = %q, want the current call's act-2", second.ActionID)
	}
}

// REQ-3560 T16 + T19 的交界：已登记的上传即使窗口已过期，重试仍返回同一条 Artifact。
// expires_at 管的是"还能不能传"，不是"登记还算不算数"。
func TestCompleteAgentArtifactUploadReplaysAfterExpiry(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "application/pdf"}}
	artifacts := &completeArtifactRepo{existing: &repo.ArtifactRecord{ID: "artifact-old", StorageObjectID: "upload-1"}}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(-time.Hour), "admin"))

	resp, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-9")
	if err != nil {
		t.Fatalf("completeAgentArtifactUpload() error = %v", err)
	}
	if resp.Result.(types.AgentArtifactUploadCompleteResponse).ArtifactID != "artifact-old" {
		t.Fatalf("result = %+v, want the already registered artifact", resp.Result)
	}
	if artifacts.createCalls != 0 {
		t.Fatal("already registered upload must not be created again")
	}
	if len(store.statKeys) != 0 {
		t.Fatal("already registered upload must not re-HEAD the object")
	}
}

// REQ-3560 T19：未登记且窗口已过期 → OBJECT_NOT_FOUND。
func TestCompleteAgentArtifactUploadRejectsExpiredSession(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "application/pdf"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(-time.Hour), "admin"))

	_, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("error = %v, want ErrAgentArtifactNotFound", err)
	}
	if artifacts.createCalls != 0 {
		t.Fatal("expired session must not create an artifact")
	}
}

// REQ-3560 T18：换个用户拿同一个 upload_id → OBJECT_NOT_FOUND（不泄露它存在）。
func TestCompleteAgentArtifactUploadRejectsOtherUser(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576, ContentType: "application/pdf"}}
	artifacts := &completeArtifactRepo{}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, draftObjectFixture(t, time.Now().Add(time.Minute), "someone-else"))

	_, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("error = %v, want ErrAgentArtifactNotFound", err)
	}
	if artifacts.createCalls != 0 {
		t.Fatal("cross-user complete must not create an artifact")
	}
}

// REQ-3560：非 Agent 上传会话的存储对象（extra 里没有绑定）同样折叠成 OBJECT_NOT_FOUND，
// 挡住"拿任意 storage_object_id 当 upload_id 来登记"这条路。
func TestCompleteAgentArtifactUploadRejectsForeignStorageObject(t *testing.T) {
	store := &completeStorage{stat: storage.ObjectStat{SizeBytes: 1048576}}
	artifacts := &completeArtifactRepo{}
	foreign := &model.StorageObject{
		Id:        "upload-1",
		ObjectKey: "activity/attachments/whatever.png",
		Status:    "DRAFT",
		CreatedBy: sql.NullString{String: "admin", Valid: true},
		Extra:     `{"activity_attachment":{"category":"activity_attachment"}}`,
	}
	logic := newAgentArtifactCompleteLogicForTest(t, store, artifacts, foreign)

	_, err := logic.completeAgentArtifactUpload("upload-1", "admin", "act-1")
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("error = %v, want ErrAgentArtifactNotFound", err)
	}
	if artifacts.createCalls != 0 {
		t.Fatal("foreign storage object must not be registered as an artifact")
	}
}

// ---- 脚手架 ----

func draftObjectFixture(t *testing.T, expiresAt time.Time, createdBy string) *model.StorageObject {
	t.Helper()
	extra, err := json.Marshal(map[string]any{
		agentArtifactUploadExtraKey: agentArtifactUploadBinding{
			WorkItemID:          "work-1",
			RequirementID:       "req-1",
			RequirementNodeID:   "node-1",
			ArtifactType:        "FINAL",
			FileName:            "report.pdf",
			Title:               "上线报告",
			Format:              "pdf",
			ExpectedContentType: "application/pdf",
			ExpectedSizeBytes:   1048576,
			ExpiresAt:           expiresAt.UTC().Format(time.RFC3339),
		},
	})
	if err != nil {
		t.Fatalf("marshal binding: %v", err)
	}
	return &model.StorageObject{
		Id:        "upload-1",
		Provider:  "s3",
		Bucket:    "bucket-a",
		ObjectKey: "codrive/artifacts/space-1/req-1/node-1/uploads/upload-1/report.pdf",
		Status:    "DRAFT",
		CreatedBy: sql.NullString{String: createdBy, Valid: true},
		Extra:     string(extra),
	}
}

func newAgentArtifactCompleteLogicForTest(
	t *testing.T,
	store storage.Client,
	artifacts repo.TaskArtifactRepository,
	object *model.StorageObject,
) *AgentMCPLogic {
	t.Helper()
	base := newFakeRequirementsModel()
	base.seed(&model.Requirements{Id: "req-1", Extra: "{}"})
	requirements := &artifactUploadRequirementsModel{fakeRequirementsModel: base, spaceID: "space-1"}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	return NewAgentMCPLogic(ctx, &svc.ServiceContext{
		Config:           config.Config{ObjectStorage: config.ObjectStorageConf{SignURLTTLSeconds: 300}},
		StorageClient:    store,
		TaskArtifactRepo: artifacts,
		ModelStores: svc.ModelStores{
			WorkItemsModel:        &fakeWorkItemsModel{store: map[string]*model.WorkItems{"work-1": requirementWorkItemFixture()}},
			RequirementsModel:     requirements,
			StorageObjectsModel:   &completeStorageObjects{object: object},
			RequirementTasksModel: &completeRequirementTasks{},
		},
	})
}
