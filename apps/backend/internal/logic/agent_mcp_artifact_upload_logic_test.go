package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// ---- 测试替身 ----

// artifactUploadStorage 同时满足 storage.Client 与 storage.UploadPresigner，
// 模拟 S3/COS/MinIO；不实现 UploadPresigner 的场景另用 artifactUploadLocalStorage。
type artifactUploadStorage struct {
	storage.Client
	presignCalls  int
	presignedKey  string
	presignedSize int64
	presignedType string
	presignErr    error
}

func (s *artifactUploadStorage) PresignPut(_ context.Context, input storage.PresignPutInput) (storage.PreparedUpload, error) {
	s.presignCalls++
	s.presignedKey = input.Key
	s.presignedSize = input.SizeBytes
	s.presignedType = input.ContentType
	if s.presignErr != nil {
		return storage.PreparedUpload{}, s.presignErr
	}
	return storage.PreparedUpload{
		Method: "PUT",
		URL:    "https://object.example.com/" + input.Key + "?X-Amz-Signature=deadbeef",
		Headers: map[string]string{
			"Content-Type":   input.ContentType,
			"Content-Length": "1",
		},
		ExpiresAt: time.Now().UTC().Add(300 * time.Second),
		Provider:  "s3",
		Bucket:    "bucket-a",
		Key:       input.Key,
	}, nil
}

func (s *artifactUploadStorage) StatObject(context.Context, string) (storage.ObjectStat, error) {
	return storage.ObjectStat{}, storage.ErrObjectNotFound
}

// artifactUploadLocalStorage 只满足 storage.Client，对应 LocalClient——
// 它拿不出外部可访问的上传地址，prepare 必须明确拒绝而不是签一个没用的 local:// 出来。
type artifactUploadLocalStorage struct {
	storage.Client
}

type artifactUploadStorageObjects struct {
	model.StorageObjectsModel
	inserted  []*model.StorageObject
	draftCnt  int
	countErr  error
	insertErr error
}

func (m *artifactUploadStorageObjects) Insert(_ context.Context, data *model.StorageObject) error {
	if m.insertErr != nil {
		return m.insertErr
	}
	copied := *data
	m.inserted = append(m.inserted, &copied)
	return nil
}

func (m *artifactUploadStorageObjects) CountDraftsByCreatorAndExtraKey(context.Context, string, string, time.Time) (int, error) {
	return m.draftCnt, m.countErr
}

// ---- 用例 ----

// REQ-3560 T9：合法文件 → 创建绑定当前用户的 DRAFT，并返回预签名 PUT 请求。
func TestPrepareAgentArtifactUploadCreatesDraftAndSignedRequest(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, requirementWorkItemFixture())

	resp, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", types.AgentArtifactUploadPrepareRequest{
		FileName:    "report.pdf",
		ContentType: "application/pdf",
		SizeBytes:   1048576,
		Title:       "上线报告",
	})
	if err != nil {
		t.Fatalf("PrepareArtifactUpload() error = %v", err)
	}
	if strings.TrimSpace(resp.UploadID) == "" {
		t.Fatal("upload_id is empty")
	}
	if resp.UploadRequest.Method != "PUT" {
		t.Fatalf("method = %q, want PUT", resp.UploadRequest.Method)
	}
	if resp.UploadRequest.URL == "" || resp.UploadRequest.Headers["Content-Type"] != "application/pdf" {
		t.Fatalf("upload_request not populated: %+v", resp.UploadRequest)
	}
	if strings.TrimSpace(resp.ExpiresAt) == "" {
		t.Fatal("expires_at is empty")
	}

	// 对象 Key 必须含 upload_id：storage_objects 有 (bucket, object_key) 唯一约束且
	// Insert 是 on-conflict-do-update，缺了 upload_id 同名重传会顶掉别人的 DRAFT。
	if !strings.Contains(store.presignedKey, resp.UploadID) {
		t.Fatalf("object key %q must contain upload_id %q", store.presignedKey, resp.UploadID)
	}
	if !strings.HasSuffix(store.presignedKey, "/report.pdf") {
		t.Fatalf("object key %q must end with the safe basename", store.presignedKey)
	}
	if !strings.Contains(store.presignedKey, "/uploads/") {
		t.Fatalf("object key %q must follow the uploads/ template", store.presignedKey)
	}
	if !strings.HasPrefix(store.presignedKey, "artifacts/space-1/req-1/node-1/uploads/") {
		t.Fatalf("object key %q does not follow the designed template", store.presignedKey)
	}
	if store.presignedSize != 1048576 {
		t.Fatalf("presigned size = %d, want 1048576", store.presignedSize)
	}

	if len(objects.inserted) != 1 {
		t.Fatalf("inserted drafts = %d, want 1", len(objects.inserted))
	}
	draft := objects.inserted[0]
	if draft.Status != "DRAFT" {
		t.Fatalf("status = %q, want DRAFT", draft.Status)
	}
	if draft.Id != resp.UploadID {
		t.Fatalf("draft id = %q, want %q", draft.Id, resp.UploadID)
	}
	if !draft.CreatedBy.Valid || draft.CreatedBy.String != "admin" {
		t.Fatalf("created_by = %+v, want admin", draft.CreatedBy)
	}
	if !draft.SizeBytes.Valid || draft.SizeBytes.Int64 != 1048576 {
		t.Fatalf("size_bytes = %+v, want 1048576", draft.SizeBytes)
	}
	// 绑定信息必须由后端写死在 DRAFT 上；complete 只认这份，不认客户端重传的字段。
	for _, needle := range []string{"agent_artifact_upload", "256ba92c-8b9d-53c8-bb71-43ea189df423", "req-1", "node-1", "FINAL", "report.pdf", "expires_at"} {
		if !strings.Contains(draft.Extra, needle) {
			t.Fatalf("draft extra %q missing %q", draft.Extra, needle)
		}
	}
}

// REQ-3560 T9：artifact_type 省略时为 FINAL，显式 WORK_ITEM_INPUT 也要能落到绑定信息里。
func TestPrepareAgentArtifactUploadHonoursArtifactType(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, requirementWorkItemFixture())

	if _, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", types.AgentArtifactUploadPrepareRequest{
		FileName: "input.md", ContentType: "text/markdown", SizeBytes: 12, ArtifactType: "work_item_input",
	}); err != nil {
		t.Fatalf("PrepareArtifactUpload() error = %v", err)
	}
	if !strings.Contains(objects.inserted[0].Extra, "WORK_ITEM_INPUT") {
		t.Fatalf("extra %q must carry the normalized WORK_ITEM_INPUT", objects.inserted[0].Extra)
	}
}

// REQ-3560 T10：超过 100 MiB 直接拒绝，且不得留下 DRAFT、不得签出上传地址。
func TestPrepareAgentArtifactUploadRejectsOversizeWithoutDraft(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, requirementWorkItemFixture())

	_, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", types.AgentArtifactUploadPrepareRequest{
		FileName: "huge.bin", ContentType: "application/octet-stream", SizeBytes: (100 << 20) + 1,
	})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("error = %v, want ErrAgentValidation", err)
	}
	if len(objects.inserted) != 0 {
		t.Fatalf("inserted drafts = %d, want 0", len(objects.inserted))
	}
	if store.presignCalls != 0 {
		t.Fatalf("presign calls = %d, want 0", store.presignCalls)
	}
}

// REQ-3560 T10 同族：非法入参一律 VALIDATION_FAILED，且不留副作用。
func TestPrepareAgentArtifactUploadValidatesInput(t *testing.T) {
	cases := []struct {
		name string
		req  types.AgentArtifactUploadPrepareRequest
	}{
		{name: "empty file name", req: types.AgentArtifactUploadPrepareRequest{FileName: "  ", SizeBytes: 10}},
		{name: "zero size", req: types.AgentArtifactUploadPrepareRequest{FileName: "a.md", SizeBytes: 0}},
		{name: "negative size", req: types.AgentArtifactUploadPrepareRequest{FileName: "a.md", SizeBytes: -1}},
		{name: "unsupported artifact type", req: types.AgentArtifactUploadPrepareRequest{FileName: "a.md", SizeBytes: 1, ArtifactType: "DRAFT"}},
		{name: "bad checksum", req: types.AgentArtifactUploadPrepareRequest{FileName: "a.md", SizeBytes: 1, ChecksumSHA256: "not-a-sha"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			store := &artifactUploadStorage{}
			objects := &artifactUploadStorageObjects{}
			logic := newAgentArtifactUploadLogicForTest(t, store, objects, requirementWorkItemFixture())
			_, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", testCase.req)
			if !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("error = %v, want ErrAgentValidation", err)
			}
			if len(objects.inserted) != 0 || store.presignCalls != 0 {
				t.Fatalf("validation failure must leave no side effect: drafts=%d presign=%d", len(objects.inserted), store.presignCalls)
			}
		})
	}
}

// REQ-3560 T10：文件名必须去路径只留 basename，防止对象 Key 被穿越。
func TestPrepareAgentArtifactUploadStripsPathFromFileName(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, requirementWorkItemFixture())

	if _, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", types.AgentArtifactUploadPrepareRequest{
		FileName: "../../etc/passwd", ContentType: "text/plain", SizeBytes: 10,
	}); err != nil {
		t.Fatalf("PrepareArtifactUpload() error = %v", err)
	}
	if strings.Contains(store.presignedKey, "..") {
		t.Fatalf("object key %q must not contain path traversal", store.presignedKey)
	}
	if !strings.HasSuffix(store.presignedKey, "/passwd") {
		t.Fatalf("object key %q must end with the safe basename", store.presignedKey)
	}
}

// REQ-3560 T11：Bug 工作项第一版不开放上传，返回 BUSINESS_RULE_BLOCKED 而非 not found——
// 这是"能看见但业务上不允许"，与越权要区分开。
func TestPrepareAgentArtifactUploadBlocksBugWorkItem(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{}
	bugWorkItem := &model.WorkItems{Id: "f5e6001f-52ff-500a-ac87-88a114a23efb", WorkItemType: "bug"}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, bugWorkItem)

	_, err := logic.PrepareArtifactUpload("f5e6001f-52ff-500a-ac87-88a114a23efb", types.AgentArtifactUploadPrepareRequest{
		FileName: "a.md", ContentType: "text/markdown", SizeBytes: 10,
	})
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatalf("error = %v, want ErrAgentBusinessRule", err)
	}
	if len(objects.inserted) != 0 || store.presignCalls != 0 {
		t.Fatal("blocked prepare must leave no side effect")
	}
}

// REQ-3560：不存在的工作项与越权工作项统一 OBJECT_NOT_FOUND，防止拿 ID 探测存在性。
func TestPrepareAgentArtifactUploadHidesUnknownWorkItem(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, nil)

	_, err := logic.PrepareArtifactUpload("7705cfdf-cd28-5c5c-9182-70b5e53d15bc", types.AgentArtifactUploadPrepareRequest{
		FileName: "a.md", ContentType: "text/markdown", SizeBytes: 10,
	})
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("error = %v, want ErrAgentArtifactNotFound", err)
	}
}

// REQ-3560 T24：本地存储签不出外部可访问的上传地址，必须明确报 transport unsupported，
// 而不是签一个 Agent 根本连不上的 local:// 地址骗自己。
func TestPrepareAgentArtifactUploadRejectsLocalStorage(t *testing.T) {
	objects := &artifactUploadStorageObjects{}
	logic := newAgentArtifactUploadLogicForTest(t, &artifactUploadLocalStorage{}, objects, requirementWorkItemFixture())

	_, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", types.AgentArtifactUploadPrepareRequest{
		FileName: "a.md", ContentType: "text/markdown", SizeBytes: 10,
	})
	if !errors.Is(err, ErrAgentUploadTransportUnsupported) {
		t.Fatalf("error = %v, want ErrAgentUploadTransportUnsupported", err)
	}
	if len(objects.inserted) != 0 {
		t.Fatal("unsupported transport must leave no draft")
	}
}

// REQ-3560 16.2：每用户未过期 DRAFT 上限 10。上限只统计 Agent 上传产生的 DRAFT，
// 不与动态区附件等既有业务互相挤占额度。
func TestPrepareAgentArtifactUploadEnforcesDraftQuota(t *testing.T) {
	store := &artifactUploadStorage{}
	objects := &artifactUploadStorageObjects{draftCnt: 10}
	logic := newAgentArtifactUploadLogicForTest(t, store, objects, requirementWorkItemFixture())

	_, err := logic.PrepareArtifactUpload("256ba92c-8b9d-53c8-bb71-43ea189df423", types.AgentArtifactUploadPrepareRequest{
		FileName: "a.md", ContentType: "text/markdown", SizeBytes: 10,
	})
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatalf("error = %v, want ErrAgentBusinessRule", err)
	}
	if len(objects.inserted) != 0 || store.presignCalls != 0 {
		t.Fatal("quota rejection must leave no side effect")
	}
}

// ---- 脚手架 ----

// artifactUploadRequirementsModel 只在共享 fake 之上补一个 space 解析——
// 共享 fake 的 GetSpaceIDByRequirementID 是 panic 桩，本用例需要真值来断言对象 Key 的 space 段。
type artifactUploadRequirementsModel struct {
	*fakeRequirementsModel
	spaceID string
}

func (m *artifactUploadRequirementsModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return m.spaceID, nil
}

func requirementWorkItemFixture() *model.WorkItems {
	return &model.WorkItems{
		Id:                "256ba92c-8b9d-53c8-bb71-43ea189df423",
		WorkItemType:      "requirement",
		RequirementId:     "req-1",
		RequirementNodeId: "node-1",
	}
}

func newAgentArtifactUploadLogicForTest(
	t *testing.T,
	store storage.Client,
	objects model.StorageObjectsModel,
	workItem *model.WorkItems,
) *AgentMCPLogic {
	t.Helper()
	base := newFakeRequirementsModel()
	base.seed(&model.Requirements{Id: "req-1", Extra: "{}"})
	requirements := &artifactUploadRequirementsModel{fakeRequirementsModel: base, spaceID: "space-1"}
	items := map[string]*model.WorkItems{}
	if workItem != nil {
		items[workItem.Id] = workItem
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	return NewAgentMCPLogic(ctx, &svc.ServiceContext{
		Config:        config.Config{ObjectStorage: config.ObjectStorageConf{SignURLTTLSeconds: 300}},
		StorageClient: store,
		ModelStores: svc.ModelStores{
			WorkItemsModel:      &fakeWorkItemsModel{store: items},
			RequirementsModel:   requirements,
			StorageObjectsModel: objects,
		},
	})
}
