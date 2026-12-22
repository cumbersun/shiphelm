package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type missionReadRepository struct {
	*fakeMissionArtifactRepo
	inactive bool
}

func (r *missionReadRepository) ListByIDs(ctx context.Context, ids []string) ([]repo.ArtifactRecord, error) {
	if r.inactive {
		return nil, nil
	}
	return r.fakeMissionArtifactRepo.ListByIDs(ctx, ids)
}
func (r *missionReadRepository) ListByTaskAndFileNames(context.Context, string, []string) ([]repo.ArtifactRecord, error) {
	return []repo.ArtifactRecord{r.record}, nil
}

type missionReadStorage struct{ agentArtifactStorage }

func (s *missionReadStorage) SignURL(context.Context, string, int) (string, error) {
	s.signCalls++
	return s.signedURL, s.signErr
}

type missionReadBindingsError struct {
	model.ArtifactOwnerBindingStore
}

func (missionReadBindingsError) FindByArtifactID(context.Context, string) (*model.ArtifactOwnerBinding, error) {
	return nil, errors.New("ownership dependency failure")
}

func TestMissionDocumentReadAliasesFailClosed(t *testing.T) {
	for _, operation := range []string{"web content", "task content", "artifact content", "filename content", "signed URL", "resolved URL", "agent inline", "agent download"} {
		for _, scenario := range []string{"allowed", "no identity", "deleted", "unbound", "dependency failure", "conflicting ownership", "requirement hint cannot override mission"} {
			t.Run(operation+"/"+scenario, func(t *testing.T) {
				artifact, task, mission := "d73f051d-7584-421d-8ff1-dee2abb791c9", "42c2cdca-4b13-4b6f-a5d5-4146b23c46a3", "42c2cdca-4b13-4b6f-a5d5-4146b23c46a2"
				record := repo.ArtifactRecord{ID: artifact, TaskID: task, FileName: "review.md", Format: "markdown", MimeType: "text/markdown", ObjectKey: "reviews/body.md", SizeBytes: 6, ArtifactKind: "FILE"}
				repository := &missionReadRepository{fakeMissionArtifactRepo: &fakeMissionArtifactRepo{record: record}}
				objects := &missionReadStorage{agentArtifactStorage: agentArtifactStorage{body: []byte("review"), signedURL: "https://objects.example/review"}}
				service := &svc.ServiceContext{TaskArtifactRepo: repository, StorageClient: objects}
				service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{byArtifact: map[string]*model.ArtifactOwnerBinding{artifact: {OwnerType: "mission", OwnerID: mission}}}
				service.TaskOwnerBindingModel = &fakeTaskOwnerBindingStore{byTaskID: map[string]*model.TaskOwnerBinding{task: {OwnerType: "mission", OwnerID: mission}}}
				service.RequirementTasksModel = &agentArtifactRequirementTasksModel{}
				disabled := false
				service.Config.Artifact.EnforceContentVisibility = &disabled
				ctx := adminMissionCtx()
				switch scenario {
				case "no identity":
					ctx = context.Background()
				case "deleted":
					repository.inactive = true
				case "unbound":
					service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{}
					service.TaskOwnerBindingModel = &fakeTaskOwnerBindingStore{}
				case "dependency failure":
					service.ArtifactOwnerBindingModel = missionReadBindingsError{}
				case "conflicting ownership":
					service.TaskOwnerBindingModel = &fakeTaskOwnerBindingStore{byTaskID: map[string]*model.TaskOwnerBinding{task: {OwnerType: "mission", OwnerID: "other-mission"}}}
				case "requirement hint cannot override mission":
					repository.record.WorkItemID = "work-item"
					ctx = context.Background()
				}
				logic := NewTaskArtifactLogic(ctx, service)
				var err error
				switch operation {
				case "web content":
					_, _, err = NewArtifactLogic(ctx, service).GetContent(artifact)
				case "task content":
					_, _, err = logic.Content(task, artifact)
				case "artifact content":
					_, _, err = logic.ContentByArtifactID(artifact)
				case "filename content":
					_, _, err = logic.ContentByFileName(task, "review.md")
				case "signed URL":
					_, err = logic.SignURL(task, artifact, 60)
				case "resolved URL":
					_, err = logic.Resolve(task, []string{"review.md"})
				case "agent inline":
					_, err = NewAgentMCPLogic(ctx, service).GetArtifact(artifact, "inline")
				case "agent download":
					_, err = NewAgentMCPLogic(ctx, service).GetArtifact(artifact, "download")
				}
				if scenario == "allowed" {
					if err != nil || objects.getCalls+objects.signCalls == 0 {
						t.Fatalf("authorized read failed: %v get=%d sign=%d", err, objects.getCalls, objects.signCalls)
					}
				} else if err == nil || objects.getCalls != 0 || objects.signCalls != 0 {
					t.Fatalf("scope bypass: %v get=%d sign=%d", err, objects.getCalls, objects.signCalls)
				}
			})
		}
	}
}

func TestRequirementContentVisibilitySwitchRemainsCompatible(t *testing.T) {
	record := repo.ArtifactRecord{ID: "requirement-document", RequirementID: "requirement", ObjectKey: "requirements/body.md"}
	objects := &missionReadStorage{agentArtifactStorage: agentArtifactStorage{body: []byte("legacy")}}
	service := &svc.ServiceContext{TaskArtifactRepo: &fakeMissionArtifactRepo{record: record}, StorageClient: objects}
	disabled := false
	service.Config.Artifact.EnforceContentVisibility = &disabled
	_, body, err := NewArtifactLogic(context.Background(), service).GetContent(record.ID)
	if err != nil || string(body) != "legacy" || objects.getCalls != 1 {
		t.Fatalf("legacy requirement switch changed: %q %v", body, err)
	}
}
