package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
)

type agentArtifactRepository struct {
	repo.TaskArtifactRepository
	record repo.ArtifactRecord
	err    error
}

func (r *agentArtifactRepository) Find(context.Context, string) (repo.ArtifactRecord, error) {
	return r.record, r.err
}

type agentArtifactStorage struct {
	storage.Client
	body              []byte
	getCalls          int
	signCalls         int
	signedURL         string
	signedTTL         int
	signedDisposition string
	signedContentType string
	getErr            error
	signErr           error
}

type agentArtifactRequirementTasksModel struct {
	model.RequirementTasksModel
	task *model.RequirementTasks
}

type agentArtifactWorkItemsModel struct {
	model.WorkItemsModel
	item *model.WorkItems
	err  error
}

func (m *agentArtifactWorkItemsModel) FindOne(context.Context, string) (*model.WorkItems, error) {
	return m.item, m.err
}

func (m *agentArtifactRequirementTasksModel) FindOne(context.Context, string) (*model.RequirementTasks, error) {
	if m.task == nil {
		return nil, model.ErrNotFound
	}
	return m.task, nil
}

func (s *agentArtifactStorage) Get(context.Context, string) ([]byte, error) {
	s.getCalls++
	return s.body, s.getErr
}

func (s *agentArtifactStorage) SignDownloadURL(_ context.Context, _ string, ttl int, disposition, contentType string) (string, error) {
	s.signCalls++
	s.signedTTL = ttl
	s.signedDisposition = disposition
	s.signedContentType = contentType
	return s.signedURL, s.signErr
}

func TestGetAgentArtifactAutoInlinesSmallUTF8TextAndReturnsDownload(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	record := repo.ArtifactRecord{
		ID: "1743cb4c-d002-5f1c-a3d4-05dffe6edd36", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "FILE", ArtifactType: "FINAL",
		ObjectKey: "artifacts/report.md", FileName: "report.md", Title: "报告", Format: "markdown",
		MimeType: "text/markdown", SizeBytes: 5, ChecksumSHA256: "abc", CreatedBy: "user-1",
		CreatedAt: now.Add(-time.Hour).Unix(),
	}
	store := &agentArtifactStorage{body: []byte("hello"), signedURL: "https://objects.example/report?signature=secret"}
	logic := newAgentArtifactLogicForTest(t, record, store, "req-1")
	logic.now = func() time.Time { return now }

	result, err := logic.GetArtifact("1743cb4c-d002-5f1c-a3d4-05dffe6edd36", "auto")
	if err != nil {
		t.Fatalf("GetArtifact() error = %v", err)
	}
	if result.Content == nil || result.Content.Encoding != "utf-8" || result.Content.Text != "hello" {
		t.Fatalf("content = %#v", result.Content)
	}
	if result.Download == nil || result.Download.URL != store.signedURL || result.Download.ExpiresAt != now.Add(2*time.Minute).Format(time.RFC3339) {
		t.Fatalf("download = %#v", result.Download)
	}
	if result.ArtifactID != record.ID || result.ContentType != record.MimeType || result.CreatedAt != now.Add(-time.Hour).Format(time.RFC3339) {
		t.Fatalf("result = %#v", result)
	}
	if store.getCalls != 1 || store.signCalls != 1 || store.signedTTL != 120 || store.signedContentType != "text/markdown" {
		t.Fatalf("storage calls get=%d sign=%d ttl=%d contentType=%q", store.getCalls, store.signCalls, store.signedTTL, store.signedContentType)
	}
	if store.signedDisposition == "" {
		t.Fatal("download content disposition must be set")
	}
}

func TestGetAgentArtifactAutoDoesNotReadLargeTextBody(t *testing.T) {
	record := repo.ArtifactRecord{
		ID: "d1eb03a5-5c59-5fb8-b1d2-c6b8569b658d", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "FILE", ObjectKey: "large.md",
		FileName: "large.md", Format: "markdown", MimeType: "text/markdown", SizeBytes: agentArtifactInlineMaxBytes + 1,
	}
	store := &agentArtifactStorage{body: []byte("must not be read"), signedURL: "https://objects.example/large"}
	logic := newAgentArtifactLogicForTest(t, record, store, "req-1")

	result, err := logic.GetArtifact(record.ID, "auto")
	if err != nil {
		t.Fatalf("GetArtifact() error = %v", err)
	}
	if result.Content != nil || result.Download == nil {
		t.Fatalf("result = %#v", result)
	}
	if store.getCalls != 0 || store.signCalls != 1 {
		t.Fatalf("storage calls get=%d sign=%d", store.getCalls, store.signCalls)
	}
}

func TestGetAgentArtifactInlineRejectsBinaryAndLargeContentWithoutReading(t *testing.T) {
	tests := []struct {
		name   string
		record repo.ArtifactRecord
		want   error
	}{
		{
			name:   "binary",
			record: repo.ArtifactRecord{ID: "1098d58e-9e90-5dae-87a2-cf52eb69bb78", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "FILE", ObjectKey: "report.pdf", FileName: "report.pdf", Format: "pdf", MimeType: "application/pdf", SizeBytes: 100},
			want:   ErrAgentArtifactContentUnsupported,
		},
		{
			name:   "large text",
			record: repo.ArtifactRecord{ID: "d1eb03a5-5c59-5fb8-b1d2-c6b8569b658d", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "FILE", ObjectKey: "large.txt", FileName: "large.txt", Format: "text", MimeType: "text/plain", SizeBytes: agentArtifactInlineMaxBytes + 1},
			want:   ErrAgentResponseTooLarge,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &agentArtifactStorage{body: []byte("must not be read"), signedURL: "https://objects.example/file"}
			logic := newAgentArtifactLogicForTest(t, tt.record, store, "req-1")
			_, err := logic.GetArtifact(tt.record.ID, "inline")
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if store.getCalls != 0 || store.signCalls != 0 {
				t.Fatalf("storage calls get=%d sign=%d", store.getCalls, store.signCalls)
			}
		})
	}
}

func TestGetAgentArtifactLinkReturnsSourceWithoutFetching(t *testing.T) {
	record := repo.ArtifactRecord{
		ID: "02f4c5b3-baf3-5246-825c-1bef1784d866", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "LINK", ArtifactType: "FINAL",
		Title: "外部文档", Format: "link", MimeType: "text/uri-list", SourceURL: "https://example.com/spec",
	}
	logic := newAgentArtifactLogicForTest(t, record, nil, "req-1")

	result, err := logic.GetArtifact(record.ID, "auto")
	if err != nil {
		t.Fatalf("GetArtifact() error = %v", err)
	}
	if result.SourceURL != record.SourceURL || result.Content != nil || result.Download != nil {
		t.Fatalf("result = %#v", result)
	}
}

func TestGetAgentArtifactRejectsLocalDownloadTransport(t *testing.T) {
	record := repo.ArtifactRecord{
		ID: "1409bbf3-88e4-5ba4-a6ef-573a3f814866", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "FILE", ObjectKey: "report.md",
		FileName: "report.md", Format: "markdown", MimeType: "text/markdown", SizeBytes: 5,
	}
	store := &agentArtifactStorage{signedURL: "local://bucket/report.md?ttl=300"}
	logic := newAgentArtifactLogicForTest(t, record, store, "req-1")

	_, err := logic.GetArtifact(record.ID, "download")
	if !errors.Is(err, ErrAgentArtifactDownloadTransportUnsupported) {
		t.Fatalf("error = %v, want ErrAgentArtifactDownloadTransportUnsupported", err)
	}
	if classification := ClassifyAgentMCPError(err); classification.Code != "DOWNLOAD_TRANSPORT_UNSUPPORTED" || classification.Status != 422 {
		t.Fatalf("classification = %#v", classification)
	}
}

func TestGetAgentArtifactResolvesBugOwnership(t *testing.T) {
	record := repo.ArtifactRecord{ID: "f715ed44-9957-5777-b14b-b04373f16756", WorkItemID: "f5e6001f-52ff-500a-ac87-88a114a23efb", ArtifactKind: "LINK", ArtifactType: "FINAL", SourceURL: "https://docs.example/bug"}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		TaskArtifactRepo: &agentArtifactRepository{record: record},
		ModelStores: svc.ModelStores{
			WorkItemsModel:    &fakeWorkItemsModel{store: map[string]*model.WorkItems{"f5e6001f-52ff-500a-ac87-88a114a23efb": {Id: "f5e6001f-52ff-500a-ac87-88a114a23efb", WorkItemType: "bug"}}},
			BugWorkItemsModel: &submittedBugWorkItemsModel{bugID: "bug-1"},
			BugsModel:         &fakeBugsModel{store: map[string]*model.Bugs{"bug-1": {Id: "bug-1"}}},
		},
	})

	result, err := logic.GetArtifact(record.ID, "auto")
	if err != nil || result.SourceURL != record.SourceURL {
		t.Fatalf("result=%#v error=%v", result, err)
	}
}

func TestGetAgentArtifactResolvesLegacyNodeAndTaskOwnership(t *testing.T) {
	tests := []struct {
		name       string
		record     repo.ArtifactRecord
		modelStore svc.ModelStores
	}{
		{
			name:   "node",
			record: repo.ArtifactRecord{ID: "50a4e184-d288-5179-97c7-7a0b0d572cb7", RequirementNodeID: "node-1", ArtifactKind: "LINK", SourceURL: "https://docs.example/node"},
			modelStore: svc.ModelStores{RequirementNodesModel: &fakeRequirementNodesModel{store: map[string]*model.RequirementNodes{
				"node-1": {Id: "node-1", RequirementId: "req-1"},
			}}},
		},
		{
			name:   "task",
			record: repo.ArtifactRecord{ID: "737f8be2-d3ed-5ce6-82fd-f7c443c942f4", TaskID: "task-1", ArtifactKind: "LINK", SourceURL: "https://docs.example/task"},
			modelStore: svc.ModelStores{RequirementTasksModel: &agentArtifactRequirementTasksModel{task: &model.RequirementTasks{
				Id: "task-1", RequirementId: sql.NullString{String: "req-1", Valid: true},
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requirements := newFakeRequirementsModel()
			requirements.seed(&model.Requirements{Id: "req-1", Extra: "{}"})
			tt.modelStore.RequirementsModel = requirements
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{
				TaskArtifactRepo: &agentArtifactRepository{record: tt.record},
				ModelStores:      tt.modelStore,
			})

			result, err := logic.GetArtifact(tt.record.ID, "auto")
			if err != nil || result.SourceURL != tt.record.SourceURL {
				t.Fatalf("result=%#v error=%v", result, err)
			}
		})
	}
}

func TestGetAgentArtifactHidesPermissionDenialAsNotFound(t *testing.T) {
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{Id: "req-1", Extra: "{}", CreatedBy: sql.NullString{String: "owner", Valid: true}})
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "stranger")
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		TaskArtifactRepo: &agentArtifactRepository{record: repo.ArtifactRecord{ID: "1743cb4c-d002-5f1c-a3d4-05dffe6edd36", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "LINK", SourceURL: "https://example.com"}},
		ModelStores: svc.ModelStores{
			WorkItemsModel:    &fakeWorkItemsModel{store: map[string]*model.WorkItems{"256ba92c-8b9d-53c8-bb71-43ea189df423": {Id: "256ba92c-8b9d-53c8-bb71-43ea189df423", RequirementId: "req-1"}}},
			RequirementsModel: requirements,
		},
	})

	_, err := logic.GetArtifact("1743cb4c-d002-5f1c-a3d4-05dffe6edd36", "auto")
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("error = %v, want ErrAgentArtifactNotFound", err)
	}
	classification := ClassifyAgentMCPError(err)
	if classification.Code != "OBJECT_NOT_FOUND" || classification.Status != 404 {
		t.Fatalf("classification = %#v", classification)
	}
}

func TestGetAgentArtifactDoesNotHideOwnershipRepositoryFailure(t *testing.T) {
	wantErr := errors.New("work item database unavailable")
	logic := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{
		TaskArtifactRepo: &agentArtifactRepository{record: repo.ArtifactRecord{
			ID: "1743cb4c-d002-5f1c-a3d4-05dffe6edd36", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "LINK", SourceURL: "https://example.com",
		}},
		ModelStores: svc.ModelStores{WorkItemsModel: &agentArtifactWorkItemsModel{err: wantErr}},
	})

	_, err := logic.GetArtifact("1743cb4c-d002-5f1c-a3d4-05dffe6edd36", "auto")
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want ownership repository error", err)
	}
}

func TestGetAgentArtifactRejectsInvalidContentMode(t *testing.T) {
	logic := newAgentArtifactLogicForTest(t, repo.ArtifactRecord{ID: "1743cb4c-d002-5f1c-a3d4-05dffe6edd36", WorkItemID: "256ba92c-8b9d-53c8-bb71-43ea189df423", ArtifactKind: "LINK"}, nil, "req-1")
	_, err := logic.GetArtifact("1743cb4c-d002-5f1c-a3d4-05dffe6edd36", "raw")
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("error = %v, want ErrAgentValidation", err)
	}
}

func newAgentArtifactLogicForTest(t *testing.T, record repo.ArtifactRecord, store storage.Client, requirementID string) *AgentMCPLogic {
	t.Helper()
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{Id: requirementID, Extra: "{}"})
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	return NewAgentMCPLogic(ctx, &svc.ServiceContext{
		Config:           config.Config{ObjectStorage: config.ObjectStorageConf{SignURLTTLSeconds: 120}},
		TaskArtifactRepo: &agentArtifactRepository{record: record},
		StorageClient:    store,
		ModelStores: svc.ModelStores{
			WorkItemsModel:    &fakeWorkItemsModel{store: map[string]*model.WorkItems{"256ba92c-8b9d-53c8-bb71-43ea189df423": {Id: "256ba92c-8b9d-53c8-bb71-43ea189df423", RequirementId: requirementID}}},
			RequirementsModel: requirements,
		},
	})
}
