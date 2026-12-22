package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestGetContentAllowsHumanMissionArtifact(t *testing.T) {
	missionID := "42c2cdca-4b13-4b6f-a5d5-4146b23c46a2"
	record := repo.ArtifactRecord{
		ID:        "d73f051d-7584-421d-8ff1-dee2abb791c9",
		FileName:  "uuid.md",
		Format:    "markdown",
		MimeType:  "text/markdown",
		ObjectKey: "missions/uuid.md",
	}
	storage := &agentArtifactStorage{body: []byte("# uuid")}
	logic := NewArtifactLogic(adminMissionCtx(), &svc.ServiceContext{
		TaskArtifactRepo: &fakeMissionArtifactRepo{record: record},
		StorageClient:    storage,
		ModelStores: svc.ModelStores{
			ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{
				byArtifact: map[string]*model.ArtifactOwnerBinding{
					record.ID: {ArtifactID: record.ID, OwnerType: taskOwnerTypeMission, OwnerID: missionID},
				},
			},
		},
	})

	got, body, err := logic.GetContent(record.ID)
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}
	if got.ID != record.ID || string(body) != "# uuid" {
		t.Fatalf("record=%+v body=%q", got, body)
	}
}

func TestGetContentAllowsAgentMissionArtifact(t *testing.T) {
	missionID := "42c2cdca-4b13-4b6f-a5d5-4146b23c46a2"
	record := repo.ArtifactRecord{
		ID:        "agent-art-1",
		TaskID:    "task-1",
		FileName:  "result.md",
		Format:    "markdown",
		MimeType:  "text/markdown",
		ObjectKey: "tasks/result.md",
	}
	storage := &agentArtifactStorage{body: []byte("ok")}
	logic := NewArtifactLogic(adminMissionCtx(), &svc.ServiceContext{
		TaskArtifactRepo: &fakeMissionArtifactRepo{record: record},
		StorageClient:    storage,
		ModelStores: svc.ModelStores{
			RequirementTasksModel: &agentArtifactRequirementTasksModel{
				task: &model.RequirementTasks{Id: "task-1", RequirementId: sql.NullString{}},
			},
			TaskOwnerBindingModel: &fakeTaskOwnerBindingStore{
				byTaskID: map[string]*model.TaskOwnerBinding{
					"task-1": {TaskID: "task-1", OwnerType: taskOwnerTypeMission, OwnerID: missionID},
				},
			},
			ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{},
		},
	})

	got, body, err := logic.GetContent(record.ID)
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}
	if got.ID != record.ID || string(body) != "ok" {
		t.Fatalf("record=%+v body=%q", got, body)
	}
}

func TestGetContentRejectsMissionArtifactWithoutPermission(t *testing.T) {
	record := repo.ArtifactRecord{
		ID:        "art-1",
		FileName:  "doc.md",
		Format:    "markdown",
		MimeType:  "text/markdown",
		ObjectKey: "missions/doc.md",
	}
	ctx := context.Background()
	service := &svc.ServiceContext{
		TaskArtifactRepo: &fakeMissionArtifactRepo{record: record},
		StorageClient:    &agentArtifactStorage{body: []byte("secret")},
		ModelStores: svc.ModelStores{
			ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{
				byArtifact: map[string]*model.ArtifactOwnerBinding{
					record.ID: {ArtifactID: record.ID, OwnerType: taskOwnerTypeMission, OwnerID: "mission-1"},
				},
			},
		},
	}
	allowNormalMissionArtifactWrite(t, service, "mission-1")
	logic := NewArtifactLogic(ctx, service)
	_, _, err := logic.GetContent(record.ID)
	if !errors.Is(err, ErrArtifactVisibilityDenied) {
		t.Fatalf("error = %v, want ErrArtifactVisibilityDenied", err)
	}
	if !IsArtifactVisibilityRejection(err) {
		t.Fatalf("error %v should be a visibility rejection", err)
	}
}

func TestEnsureArtifactRecordReadableRejectsUnboundArtifact(t *testing.T) {
	err := EnsureArtifactRecordReadable(adminMissionCtx(), &svc.ServiceContext{
		ModelStores: svc.ModelStores{ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{}},
	}, NewLifecycleAPILogic(adminMissionCtx(), &svc.ServiceContext{}), repo.ArtifactRecord{ID: "orphan-1"})
	if !errors.Is(err, ErrArtifactOwnerNotFound) {
		t.Fatalf("error = %v, want ErrArtifactOwnerNotFound", err)
	}
}
