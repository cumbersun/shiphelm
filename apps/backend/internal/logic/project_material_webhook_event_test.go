package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestPublishProjectMaterialWebhookEventQueuesArtifactCreated(t *testing.T) {
	t.Parallel()
	webhookRepo := &fakeWebhookRepo{}
	material := types.UploadProjectMaterialResponse{
		URL:             "https://cdn.example.com/artifact/dev/proj-1/note.txt",
		ObjectKey:       "artifact/dev/proj-1/note.txt",
		Bucket:          "bucket-1",
		FileName:        "note.txt",
		ContentType:     "text/plain",
		SizeBytes:       42,
		Checksum:        "sha256:abc",
		StorageObjectID: "storage-object-1",
		ProjectID:       "proj-1",
		EntityType:      "bug",
		EntityID:        "bug-1",
	}

	err := publishProjectMaterialWebhookEvent(context.Background(), &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{
			BugsModel:     &projectMaterialBugsModel{bug: &model.Bugs{Id: "bug-1", ProjectId: sql.NullString{String: "proj-1", Valid: true}}},
			ProjectsModel: &projectMaterialProjectsModel{spaceID: "space-1"},
		},
	}, material, "rich-text", "user-1")
	if err != nil {
		t.Fatalf("publishProjectMaterialWebhookEvent(context.Background(), ) error = %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "artifact.created" || event.ObjectType != "artifact" || event.ObjectID != "storage-object-1" {
		t.Fatalf("unexpected event identity: %#v", event)
	}
	if event.ScopeType != "space" || event.ScopeID != "space-1" {
		t.Fatalf("unexpected event scope: %s/%s", event.ScopeType, event.ScopeID)
	}

	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if envelope.EventType != "artifact.created" || envelope.Object["id"] != "storage-object-1" {
		t.Fatalf("unexpected envelope identity: %#v", envelope)
	}
	if envelope.Payload["downloadUrl"] != material.URL || envelope.Payload["sourceUrl"] != material.URL {
		t.Fatalf("expected material URL in payload, got %#v", envelope.Payload)
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("expected metadata map, got %#v", envelope.Payload["metadata"])
	}
	if metadata["codriveProjectId"] != "proj-1" || metadata["codriveArtifactId"] != "storage-object-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	if envelope.Payload["entityType"] != "bug" || envelope.Payload["entityId"] != "bug-1" || envelope.Payload["bugId"] != "bug-1" {
		t.Fatalf("expected bug material relation fields, got %#v", envelope.Payload)
	}
	if envelope.Scope["entityType"] != "bug" || envelope.Scope["entityId"] != "bug-1" || envelope.Scope["bugId"] != "bug-1" {
		t.Fatalf("expected bug material relation scope, got %#v", envelope.Scope)
	}
	if metadata["entityType"] != "bug" || metadata["entityId"] != "bug-1" || metadata["codriveBugId"] != "bug-1" {
		t.Fatalf("expected bug metadata, got %#v", metadata)
	}
}

func TestPublishStandaloneBugMaterialUsesPrimaryBusinessSpace(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	material := types.UploadProjectMaterialResponse{
		URL:             "https://cdn.example.com/artifact/dev/standalone.txt",
		ObjectKey:       "artifact/dev/standalone.txt",
		Bucket:          "bucket-1",
		FileName:        "standalone.txt",
		ContentType:     "text/plain",
		SizeBytes:       42,
		Checksum:        "sha256:abc",
		StorageObjectID: "storage-object-standalone",
		EntityType:      "bug",
		EntityID:        "bug-standalone",
	}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{BugsModel: &projectMaterialBugsModel{bug: &model.Bugs{
			Id:                "bug-standalone",
			PrimaryBusinessId: "business-standalone",
		}}},
		SpaceIDQueryRepo: &projectMaterialSpaceQuery{spaceID: "space-standalone"},
	}

	if err := publishProjectMaterialWebhookEvent(context.Background(), svcCtx, material, "bug-attachment", "user-1"); err != nil {
		t.Fatalf("publish standalone Bug material: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.ScopeType != "space" || event.ScopeID != "space-standalone" {
		t.Fatalf("unexpected standalone Bug material scope: %s/%s", event.ScopeType, event.ScopeID)
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if envelope.Scope["spaceId"] != "space-standalone" || envelope.Payload["spaceId"] != "space-standalone" {
		t.Fatalf("standalone Bug material missing business space: %#v", envelope)
	}
}

func TestPublishBugMaterialUsesRequirementSpaceOverConflictingProjectAndBusiness(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	material := types.UploadProjectMaterialResponse{
		URL:             "https://cdn.example.com/conflict.md",
		StorageObjectID: "storage-object-conflict",
		FileName:        "conflict.md",
		ProjectID:       "request-project",
		EntityType:      "bug",
		EntityID:        "bug-conflict",
	}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{
			BugsModel: &projectMaterialBugsModel{bug: &model.Bugs{
				Id:                "bug-conflict",
				RequirementId:     sql.NullString{String: "requirement-1", Valid: true},
				ProjectId:         sql.NullString{String: "bug-project", Valid: true},
				PrimaryBusinessId: "business-1",
			}},
			RequirementsModel: &workItemWebhookRequirementsModel{spaceID: "space-requirement"},
			ProjectsModel:     &projectMaterialProjectsModel{spaceID: "space-project"},
		},
		SpaceIDQueryRepo: &projectMaterialSpaceQuery{spaceID: "space-business"},
	}

	if err := publishProjectMaterialWebhookEvent(context.Background(), svcCtx, material, "bug-attachment", "user-1"); err != nil {
		t.Fatalf("publish Bug material: %v", err)
	}
	if len(webhookRepo.events) != 1 || webhookRepo.events[0].ScopeType != "space" || webhookRepo.events[0].ScopeID != "space-requirement" {
		t.Fatalf("event route = %#v, want canonical requirement space", webhookRepo.events)
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if envelope.Scope["projectId"] != "bug-project" || envelope.Scope["spaceId"] != "space-requirement" {
		t.Fatalf("Bug material retained request context instead of Bug context: %#v", envelope.Scope)
	}
}

type projectMaterialBugsModel struct {
	model.BugsModel
	bug *model.Bugs
}

type projectMaterialProjectsModel struct {
	model.ProjectsModel
	spaceID string
}

func (m *projectMaterialProjectsModel) GetSpaceIDByProjectID(context.Context, string) (string, error) {
	return m.spaceID, nil
}

func (m *projectMaterialBugsModel) FindOne(context.Context, string) (*model.Bugs, error) {
	return m.bug, nil
}

type projectMaterialSpaceQuery struct {
	repo.SpaceIDQueryRepo
	spaceID string
}

func (m *projectMaterialSpaceQuery) GetSpaceIDByBusinessID(context.Context, string) (string, error) {
	return m.spaceID, nil
}

func TestPublishProjectMaterialWebhookEventAsyncDoesNotBlock(t *testing.T) {
	t.Parallel()
	webhookRepo := &blockingProjectMaterialWebhookRepo{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
		created: make(chan struct{}, 1),
	}
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			close(webhookRepo.release)
		})
	}
	defer release()
	material := types.UploadProjectMaterialResponse{
		URL:             "https://cdn.example.com/artifact/dev/proj-1/note.txt",
		ObjectKey:       "artifact/dev/proj-1/note.txt",
		Bucket:          "bucket-1",
		FileName:        "note.txt",
		ContentType:     "text/plain",
		SizeBytes:       42,
		Checksum:        "sha256:abc",
		StorageObjectID: "storage-object-1",
		ProjectID:       "proj-1",
	}

	returned := make(chan struct{})
	go func() {
		publishProjectMaterialWebhookEventAsync(context.Background(), &svc.ServiceContext{WebhookRepo: webhookRepo}, material, "rich-text", "user-1")
		close(returned)
	}()

	select {
	case <-returned:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("publishProjectMaterialWebhookEventAsync blocked on webhook persistence")
	}
	select {
	case <-webhookRepo.entered:
	case <-time.After(time.Second):
		t.Fatal("expected async webhook goroutine to start persisting event")
	}

	release()
	select {
	case <-webhookRepo.created:
	case <-time.After(time.Second):
		t.Fatal("expected async webhook goroutine to finish after release")
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
}

type blockingProjectMaterialWebhookRepo struct {
	fakeWebhookRepo
	entered chan struct{}
	release chan struct{}
	created chan struct{}
}

func (f *blockingProjectMaterialWebhookRepo) CreateEvent(ctx context.Context, rec repo.WebhookEventRecord) (repo.WebhookEventRecord, error) {
	f.entered <- struct{}{}
	<-f.release
	created, err := f.fakeWebhookRepo.CreateEvent(ctx, rec)
	f.created <- struct{}{}
	return created, err
}
