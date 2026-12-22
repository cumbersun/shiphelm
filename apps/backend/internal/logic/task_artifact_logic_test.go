package logic

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestUploadWithRefsUsesRequestArtifactIDForOverwrite(t *testing.T) {
	header := newMultipartFileHeader(t, "report.md", "updated content")
	artifactRepo := &uploadTestArtifactRepo{
		existing: repo.ArtifactRecord{
			ID:                "artifact-1",
			TaskID:            "task-1",
			RequirementNodeID: "node-1",
			WorkItemID:        "work-item-1",
			FileName:          "report.md",
			Title:             "old report",
			Format:            "markdown",
			MimeType:          "text/markdown",
			ObjectKey:         "old/object/key",
		},
	}
	svcCtx := &svc.ServiceContext{
		ModelStores:      svc.ModelStores{TaskRepo: &uploadTestTaskRepo{task: types.Task{ID: "task-1", RequirementID: "req-1", RequirementNodeID: "node-1", WorkItemID: "work-item-1"}}},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}

	resp, err := NewTaskArtifactLogic(context.Background(), svcCtx).UploadWithRefs(types.UploadArtifactRequest{
		TaskID:     "task-1",
		ArtifactID: "artifact-1",
		Format:     "markdown",
		Title:      "new report",
	}, header)
	if err != nil {
		t.Fatalf("upload with refs: %v", err)
	}
	if resp.ArtifactID != "artifact-1" {
		t.Fatalf("artifact id = %q, want artifact-1", resp.ArtifactID)
	}
	if artifactRepo.createCalled {
		t.Fatalf("expected overwrite to avoid Create")
	}
	if !artifactRepo.replaceCalled || artifactRepo.replaceArtifactID != "artifact-1" {
		t.Fatalf("ReplaceContent not called with request artifact id: called=%v id=%q", artifactRepo.replaceCalled, artifactRepo.replaceArtifactID)
	}
	if artifactRepo.replaceInput.WorkItemID != "work-item-1" {
		t.Fatalf("replace WorkItemID = %q, want task work item", artifactRepo.replaceInput.WorkItemID)
	}
	if len(artifactRepo.ensureCalls) != 0 {
		t.Fatalf("ensure calls = %d, want 0 because ReplaceContent already emits artifact.updated", len(artifactRepo.ensureCalls))
	}
}

func TestUploadWithRefsCreateDoesNotDuplicateArtifactCreatedWebhookEvent(t *testing.T) {
	header := newMultipartFileHeader(t, "result.md", "new content")
	artifactRepo := &uploadTestArtifactRepo{
		createRecord: repo.ArtifactRecord{
			ID:                "artifact-2",
			TaskID:            "task-2",
			RequirementNodeID: "node-2",
			WorkItemID:        "work-item-2",
			FileName:          "result.md",
			Title:             "new result",
			Format:            "markdown",
			MimeType:          "text/markdown",
			ObjectKey:         "object/key",
		},
	}
	svcCtx := &svc.ServiceContext{
		ModelStores:      svc.ModelStores{TaskRepo: &uploadTestTaskRepo{task: types.Task{ID: "task-2", RequirementID: "req-2", RequirementNodeID: "node-2", WorkItemID: "work-item-2"}}},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}

	resp, err := NewTaskArtifactLogic(context.Background(), svcCtx).UploadWithRefs(types.UploadArtifactRequest{
		TaskID: "task-2",
		Format: "markdown",
		Title:  "new result",
	}, header)
	if err != nil {
		t.Fatalf("upload with refs: %v", err)
	}
	if resp.ArtifactID != "artifact-2" {
		t.Fatalf("artifact id = %q, want artifact-2", resp.ArtifactID)
	}
	if !artifactRepo.createCalled || artifactRepo.replaceCalled {
		t.Fatalf("expected Create only, create=%v replace=%v", artifactRepo.createCalled, artifactRepo.replaceCalled)
	}
	if artifactRepo.createInput.ArtifactType != "FINAL" || resp.ArtifactType != "FINAL" {
		t.Fatalf("requirement artifact should be final by default, input type=%q resp=%q", artifactRepo.createInput.ArtifactType, resp.ArtifactType)
	}
	if len(artifactRepo.ensureCalls) != 0 {
		t.Fatalf("ensure calls = %d, want 0 because Create already emits artifact.created", len(artifactRepo.ensureCalls))
	}
}

func TestUploadWithRefsCreatesRequirementDocumentWithoutNodeOrWorkItem(t *testing.T) {
	header := newMultipartFileHeader(t, "notes.md", "requirement notes")
	artifactRepo := &uploadTestArtifactRepo{createRecord: repo.ArtifactRecord{ID: "artifact-req"}}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{
			row:     &model.Requirements{Id: "req-1", ProjectId: sql.NullString{String: "project-1", Valid: true}},
			spaceID: "space-1",
		}},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}
	_, err := NewTaskArtifactLogic(context.Background(), svcCtx).UploadWithRefs(types.UploadArtifactRequest{
		RequirementID: "req-1", Format: "markdown", ArtifactType: "FINAL",
	}, header)
	if err != nil {
		t.Fatalf("upload requirement document: %v", err)
	}
	if got := artifactRepo.createInput; got.RequirementID != "req-1" || got.RequirementNodeID != "" || got.WorkItemID != "" || got.ProjectID != "project-1" {
		t.Fatalf("unexpected requirement ownership: %#v", got)
	}
	if got := artifactRepo.createInput.Object.Key; !strings.Contains(got, "/req-1/requirement/") {
		t.Fatalf("requirement document key = %q", got)
	}
}

func TestRequirementDocumentUploadAndListDoNotRequireNodesOrWorkItems(t *testing.T) {
	requirements := &taskArtifactRequirementsModel{
		row:     &model.Requirements{Id: "req-1", ProjectId: sql.NullString{String: "project-1", Valid: true}, CreatedBy: sql.NullString{String: "user-1", Valid: true}},
		spaceID: "space-1",
	}
	artifactRepo := &uploadTestArtifactRepo{createRecord: repo.ArtifactRecord{ID: "artifact-req"}}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
			TaskArtifactsModel: &requirementDocumentArtifactsModel{rows: []*model.TaskArtifact{{
				Id: "artifact-req", RequirementId: "req-1", ArtifactType: "FINAL",
				FileName: sql.NullString{String: "notes.md", Valid: true}, Format: "markdown",
			}}},
		},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}
	l := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), svcCtx)
	if _, err := l.UploadRequirementArtifact("req-1", types.UploadArtifactRequest{}, newMultipartFileHeader(t, "notes.md", "hello")); err != nil {
		t.Fatalf("upload without node or work item: %v", err)
	}
	if got := artifactRepo.createInput; got.RequirementID != "req-1" || got.RequirementNodeID != "" || got.WorkItemID != "" {
		t.Fatalf("incorrect document scope: %#v", got)
	}
	listed, err := l.ListRequirementArtifacts("req-1", types.ListRequirementArtifactsQuery{Scope: "requirement"})
	if err != nil || len(listed.Artifacts) != 1 || listed.Artifacts[0].ArtifactID != "artifact-req" {
		t.Fatalf("list requirement documents: %#v, %v", listed, err)
	}
	if _, err := l.UploadRequirementArtifact("req-1", types.UploadArtifactRequest{}, newMultipartFileHeader(t, "bad.pdf", "hello")); err == nil || err.Error() != "unsupported requirement document format" {
		t.Fatalf("unsupported upload error = %v", err)
	}
	if _, err := NewLifecycleAPILogic(context.Background(), svcCtx).UploadRequirementArtifact(
		"req-1", types.UploadArtifactRequest{}, newMultipartFileHeader(t, "private.md", "hello"),
	); err != ErrPermDocumentUpload {
		t.Fatalf("unauthenticated upload error = %v", err)
	}
}

func TestRequirementDocumentContentAndDeleteStayWithinRequirement(t *testing.T) {
	artifactRepo := &requirementDocumentDeletionRepo{uploadTestArtifactRepo: &uploadTestArtifactRepo{
		existing: repo.ArtifactRecord{
			ID: "artifact-1", RequirementID: "req-1", ObjectKey: "document/object",
			CreatedBy: "creator-1", ArtifactType: "FINAL",
		},
	}}
	storageClient := &submittedBugStorageClient{body: []byte("document body")}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{row: &model.Requirements{
			Id: "req-1", CreatedBy: sql.NullString{String: "creator-1", Valid: true},
		}}},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    storageClient,
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "creator-1")
	content, body, err := NewLifecycleAPILogic(ctx, svcCtx).GetRequirementArtifactContent("req-1", "artifact-1")
	if err != nil || content.ID != "artifact-1" || string(body) != "document body" || storageClient.key != "document/object" {
		t.Fatalf("get requirement document: %#v, %q, %v", content, body, err)
	}
	if _, _, err := NewLifecycleAPILogic(ctx, svcCtx).GetRequirementArtifactContent("req-2", "artifact-1"); err == nil || err.Error() != "artifact not found" {
		t.Fatalf("cross-requirement content error = %v", err)
	}
	if _, _, err := NewLifecycleAPILogic(context.Background(), svcCtx).GetRequirementArtifactContent("req-1", "artifact-1"); err != ErrPermDocumentView {
		t.Fatalf("unauthenticated content error = %v", err)
	}
	if _, err := NewTaskArtifactLogic(ctx, svcCtx).DeleteByRequirement("req-2", "artifact-1"); err == nil || err.Error() != "artifact outside requirement" {
		t.Fatalf("cross-requirement delete error = %v", err)
	}
	if _, err := NewTaskArtifactLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "other-user"), svcCtx).DeleteByRequirement("req-1", "artifact-1"); err != ErrPermRequirementDocumentDelete {
		t.Fatalf("non-creator delete error = %v", err)
	}
	if _, err := NewTaskArtifactLogic(ctx, svcCtx).DeleteByRequirement("req-1", "artifact-1"); err != nil || !artifactRepo.deleted {
		t.Fatalf("delete own requirement document: deleted=%v err=%v", artifactRepo.deleted, err)
	}
}

type requirementDocumentDeletionRepo struct {
	*uploadTestArtifactRepo
	deleted bool
}

func (r *requirementDocumentDeletionRepo) Delete(_ context.Context, _ string, _ string, _ ...repo.ArtifactWebhookContext) error {
	r.deleted = true
	return nil
}

type requirementDocumentArtifactsModel struct {
	model.TaskArtifactsModel
	rows []*model.TaskArtifact
}

func (m *requirementDocumentArtifactsModel) FindActiveRequirementDocuments(_ context.Context, requirementID string) ([]*model.TaskArtifact, error) {
	if requirementID != "req-1" {
		return nil, fmt.Errorf("unexpected requirement %s", requirementID)
	}
	return m.rows, nil
}

func TestUploadWithRefsStandaloneBugUsesPrimaryBusinessSpace(t *testing.T) {
	header := newMultipartFileHeader(t, "root-cause.md", "root cause")
	artifactRepo := &uploadTestArtifactRepo{createRecord: repo.ArtifactRecord{ID: "artifact-bug-1"}}
	spaceQuery := &taskArtifactSpaceQuery{spaceID: "space-business-1"}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			TaskRepo:          &uploadTestTaskRepo{task: types.Task{ID: "task-bug-1", WorkItemID: "work-item-bug-1"}},
			WorkItemsModel:    &taskArtifactWorkItemsModel{item: &model.WorkItems{Id: "work-item-bug-1", WorkItemType: "bug"}},
			BugWorkItemsModel: &submittedBugWorkItemsModel{bugID: "bug-1"},
			BugsModel: &taskArtifactBugsModel{bug: &model.Bugs{
				Id:                "bug-1",
				PrimaryBusinessId: "business-1",
			}},
		},
		SpaceIDQueryRepo: spaceQuery,
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}

	if _, err := NewTaskArtifactLogic(context.Background(), svcCtx).UploadWithRefs(types.UploadArtifactRequest{
		TaskID: "task-bug-1",
		Format: "markdown",
		Title:  "Root Cause",
	}, header); err != nil {
		t.Fatalf("upload standalone bug artifact: %v", err)
	}
	if got := artifactRepo.createInput.Object.Key; !strings.HasPrefix(got, "artifacts/space-business-1/") {
		t.Fatalf("artifact object key = %q, want business space prefix", got)
	}
	if spaceQuery.businessID != "business-1" {
		t.Fatalf("business lookup = %q, want business-1", spaceQuery.businessID)
	}
}

func TestUploadWithRefsRequirementWorkItemDoesNotLookupBug(t *testing.T) {
	header := newMultipartFileHeader(t, "requirement.md", "requirement result")
	artifactRepo := &uploadTestArtifactRepo{createRecord: repo.ArtifactRecord{ID: "artifact-requirement-1"}}
	bugLinks := &submittedBugWorkItemsModel{bugID: "unexpected-bug"}
	requirements := &taskArtifactRequirementsModel{
		row: &model.Requirements{
			Id:        "requirement-1",
			ProjectId: sql.NullString{String: "project-1", Valid: true},
		},
		spaceID: "space-requirement-1",
	}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			TaskRepo: &uploadTestTaskRepo{task: types.Task{ID: "task-requirement-1", WorkItemID: "work-item-requirement-1"}},
			WorkItemsModel: &taskArtifactWorkItemsModel{item: &model.WorkItems{
				Id:                "work-item-requirement-1",
				WorkItemType:      "requirement",
				RequirementId:     "requirement-1",
				RequirementNodeId: "node-1",
			}},
			RequirementsModel: requirements,
			BugWorkItemsModel: bugLinks,
		},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}

	resp, err := NewTaskArtifactLogic(context.Background(), svcCtx).UploadWithRefs(types.UploadArtifactRequest{
		TaskID:       "task-requirement-1",
		Format:       "markdown",
		Title:        "Requirement Result",
		BugFinalMode: true,
	}, header)
	if err != nil {
		t.Fatalf("upload requirement WorkItem artifact: %v", err)
	}
	if bugLinks.findBugCalls != 0 {
		t.Fatalf("Bug lookup calls = %d, want 0 for requirement WorkItem", bugLinks.findBugCalls)
	}
	if artifactRepo.createInput.RequirementID != "requirement-1" || artifactRepo.createInput.RequirementNodeID != "node-1" || artifactRepo.createInput.ProjectID != "project-1" {
		t.Fatalf("unexpected requirement ownership: %#v", artifactRepo.createInput)
	}
	if got := artifactRepo.createInput.Object.Key; !strings.HasPrefix(got, "artifacts/space-requirement-1/requirement-1/node-1/") {
		t.Fatalf("artifact object key = %q, want requirement Space path", got)
	}
	if resp.ArtifactType != "FINAL" {
		t.Fatalf("artifact type = %q, want FINAL for requirement WorkItem", resp.ArtifactType)
	}
}

func TestUploadWithRefsBugUsesRequirementSpaceBeforeProjectAndBusiness(t *testing.T) {
	header := newMultipartFileHeader(t, "root-cause.md", "root cause")
	artifactRepo := &uploadTestArtifactRepo{createRecord: repo.ArtifactRecord{ID: "artifact-bug-priority"}}
	requirements := &taskArtifactRequirementsModel{spaceID: "space-requirement"}
	projects := &taskArtifactProjectsModel{spaceID: "space-project"}
	spaceQuery := &taskArtifactSpaceQuery{spaceID: "space-business"}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			TaskRepo:       &uploadTestTaskRepo{task: types.Task{ID: "task-bug-priority", WorkItemID: "work-item-bug-priority"}},
			WorkItemsModel: &taskArtifactWorkItemsModel{item: &model.WorkItems{Id: "work-item-bug-priority", WorkItemType: "bug"}},
			BugWorkItemsModel: &submittedBugWorkItemsModel{
				bugID: "bug-priority",
			},
			BugsModel: &taskArtifactBugsModel{bug: &model.Bugs{
				Id:                "bug-priority",
				RequirementId:     sql.NullString{String: "requirement-priority", Valid: true},
				ProjectId:         sql.NullString{String: "project-priority", Valid: true},
				PrimaryBusinessId: "business-priority",
			}},
			RequirementsModel: requirements,
			ProjectsModel:     projects,
		},
		SpaceIDQueryRepo: spaceQuery,
		TaskArtifactRepo: artifactRepo,
		StorageClient:    uploadTestStorageClient{},
	}

	if _, err := NewTaskArtifactLogic(context.Background(), svcCtx).UploadWithRefs(types.UploadArtifactRequest{
		TaskID: "task-bug-priority",
		Format: "markdown",
		Title:  "Root Cause",
	}, header); err != nil {
		t.Fatalf("upload Bug artifact: %v", err)
	}
	if requirements.spaceCalls != 1 || projects.spaceCalls != 0 || spaceQuery.businessID != "" {
		t.Fatalf("space lookups requirement=%d project=%d business=%q, want requirement only", requirements.spaceCalls, projects.spaceCalls, spaceQuery.businessID)
	}
	if artifactRepo.createInput.RequirementID != "requirement-priority" || artifactRepo.createInput.ProjectID != "project-priority" {
		t.Fatalf("unexpected Bug ownership: %#v", artifactRepo.createInput)
	}
	if got := artifactRepo.createInput.Object.Key; !strings.HasPrefix(got, "artifacts/space-requirement/requirement-priority/") {
		t.Fatalf("artifact object key = %q, want requirement Space path", got)
	}
}

func TestResolveBugAgentNexusContextUsesPrimaryBusinessSpace(t *testing.T) {
	spaceQuery := &taskArtifactSpaceQuery{spaceID: "space-business-1"}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{BugsModel: &taskArtifactBugsModel{bug: &model.Bugs{
			Id:                "bug-1",
			PrimaryBusinessId: "business-1",
		}}},
		SpaceIDQueryRepo: spaceQuery,
	}

	bug, spaceID, err := NewTaskArtifactLogic(context.Background(), svcCtx).resolveBugAgentNexusContext("bug-1", "")
	if err != nil {
		t.Fatalf("resolve Bug Nexus context: %v", err)
	}
	if bug == nil || bug.Id != "bug-1" || spaceID != "space-business-1" {
		t.Fatalf("unexpected Bug Nexus context: bug=%#v spaceID=%q", bug, spaceID)
	}
}

func TestImportSubmittedBugArtifactsFinalizesLatestAndKeepsHistoryFinal(t *testing.T) {
	t.Parallel()

	enabled := true
	artifactRepo := &submittedBugArtifactRepo{records: map[string]repo.ArtifactRecord{
		"old-submitted": {
			ID:           "old-submitted",
			TaskID:       "task-1",
			WorkItemID:   "work-item-1",
			ArtifactType: "DRAFT",
			ObjectKey:    "old.md",
			CreatedAt:    100,
			UpdatedAt:    100,
			CreatedBy:    "agent-1",
		},
		"new-submitted": {
			ID:           "new-submitted",
			TaskID:       "task-1",
			WorkItemID:   "work-item-1",
			ArtifactType: "DRAFT",
			ObjectKey:    "new.md",
			CreatedAt:    200,
			UpdatedAt:    200,
			CreatedBy:    "agent-1",
		},
	}}
	artifactsModel := &demoteTestTaskArtifactsModel{rows: []*model.TaskArtifact{{
		Id:           "old-final",
		TaskId:       sql.NullString{String: "task-old", Valid: true},
		WorkItemId:   sql.NullString{String: "work-item-1", Valid: true},
		ArtifactType: "FINAL",
	}}}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{Webhook: config.WebhookConf{
			Enabled:       &enabled,
			WorkerEnabled: &enabled,
			Nexus: config.NexusWebhookConf{
				Enabled: &enabled,
				URL:     "http://nexus.local",
				Auth:    config.NexusWebhookAuthConf{APIKey: "key", Authorization: "Bearer token"},
			},
		}},
		ModelStores: svc.ModelStores{
			TaskRepo:           &uploadTestTaskRepo{task: types.Task{ID: "task-1", WorkItemID: "work-item-1", AgentID: "agent-1"}},
			WorkItemsModel:     &taskArtifactWorkItemsModel{item: &model.WorkItems{Id: "work-item-1", WorkItemType: "bug"}},
			BugWorkItemsModel:  &submittedBugWorkItemsModel{bugID: "bug-1", workItemIDs: []string{"work-item-1"}},
			TaskArtifactsModel: artifactsModel,
		},
		TaskArtifactRepo: artifactRepo,
	}

	NewTaskArtifactLogic(context.Background(), svcCtx).importSubmittedBugArtifactsToNexus("task-1", []string{"old-submitted", "new-submitted"})

	if len(artifactRepo.updates) != 1 {
		t.Fatalf("updates len = %d, want 1: %#v", len(artifactRepo.updates), artifactRepo.updates)
	}
	if artifactRepo.updates[0].artifactID != "new-submitted" || artifactRepo.updates[0].artifactType != "FINAL" {
		t.Fatalf("latest submitted artifact should be marked FINAL first: %#v", artifactRepo.updates[0])
	}
	if artifactRepo.updates[0].contexts[0].BugID != "bug-1" || artifactRepo.updates[0].contexts[0].WorkItemID != "work-item-1" {
		t.Fatalf("unexpected finalization context: %#v", artifactRepo.updates[0].contexts)
	}
	if artifactsModel.artifactType != "" {
		t.Fatalf("previous finals should not be queried for demotion, got artifact type %q", artifactsModel.artifactType)
	}
}

func TestImportSubmittedBugArtifactsEmitsUpdatedWhenAlreadyFinal(t *testing.T) {
	t.Parallel()

	enabled := true
	artifactRepo := &submittedBugArtifactRepo{records: map[string]repo.ArtifactRecord{
		"submitted-final": {
			ID:           "submitted-final",
			TaskID:       "task-1",
			WorkItemID:   "work-item-1",
			ArtifactType: "FINAL",
			ObjectKey:    "final.md",
			CreatedAt:    200,
			UpdatedAt:    200,
			CreatedBy:    "agent-1",
		},
	}}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{Webhook: config.WebhookConf{
			Enabled:       &enabled,
			WorkerEnabled: &enabled,
			Nexus: config.NexusWebhookConf{
				Enabled: &enabled,
				URL:     "http://nexus.local",
				Auth:    config.NexusWebhookAuthConf{APIKey: "key", Authorization: "Bearer token"},
			},
		}},
		ModelStores: svc.ModelStores{
			TaskRepo:          &uploadTestTaskRepo{task: types.Task{ID: "task-1", WorkItemID: "work-item-1", AgentID: "agent-1"}},
			WorkItemsModel:    &taskArtifactWorkItemsModel{item: &model.WorkItems{Id: "work-item-1", WorkItemType: "bug"}},
			BugWorkItemsModel: &submittedBugWorkItemsModel{bugID: "bug-1", workItemIDs: []string{"work-item-1"}},
		},
		TaskArtifactRepo: artifactRepo,
	}

	NewTaskArtifactLogic(context.Background(), svcCtx).importSubmittedBugArtifactsToNexus("task-1", []string{"submitted-final"})

	if len(artifactRepo.updates) != 0 {
		t.Fatalf("updates len = %d, want 0 for already FINAL", len(artifactRepo.updates))
	}
	if len(artifactRepo.ensureCalls) != 1 {
		t.Fatalf("ensure calls = %d, want 1", len(artifactRepo.ensureCalls))
	}
	ensure := artifactRepo.ensureCalls[0]
	if ensure.eventType != "artifact.updated" || ensure.record.ID != "submitted-final" {
		t.Fatalf("unexpected ensure call: %#v", ensure)
	}
	if ensure.context.BugID != "bug-1" || ensure.context.WorkItemID != "work-item-1" {
		t.Fatalf("unexpected ensure context: %#v", ensure.context)
	}
}

func TestImportSubmittedBugArtifactsUsesDirectImportWhenNexusEnabled(t *testing.T) {
	enabled := true
	requestSeen := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case requestSeen <- struct{}{}:
		default:
		}
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/v1/integration/providers/Codrive/material-import-jobs" {
			t.Errorf("unexpected Nexus request %s %s", r.Method, r.URL.EscapedPath())
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse Nexus multipart form: %v", err)
		}
		if got := r.FormValue("spaceId"); got != "space-business-1" {
			t.Errorf("Nexus spaceId = %q, want space-business-1", got)
		}
		if got := r.FormValue("context[intent]"); got != "adopt" {
			t.Errorf("Nexus context intent = %q, want adopt", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"job":{"id":"job-1","workspaceId":"workspace-1","status":"queued","materialId":"material-1","stages":{}},"materialId":"material-1"}`))
	}))
	defer server.Close()

	artifactRepo := &submittedBugArtifactRepo{
		updateErr: fmt.Errorf("webhook context lookup failed"),
		records: map[string]repo.ArtifactRecord{
			"submitted": {
				ID:           "submitted",
				TaskID:       "task-1",
				WorkItemID:   "work-item-1",
				ArtifactType: "DRAFT",
				ObjectKey:    "artifact.md",
				FileName:     "artifact.md",
				MimeType:     "text/markdown",
				CreatedAt:    200,
				UpdatedAt:    200,
				CreatedBy:    "agent-1",
			},
		},
	}
	storageClient := &submittedBugStorageClient{body: []byte("# Root cause")}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			Nexus: config.NexusConf{
				Enabled:  &enabled,
				BaseURL:  server.URL,
				APIKey:   "key",
				APIToken: "token",
			},
			Webhook: config.WebhookConf{
				Enabled:       &enabled,
				WorkerEnabled: &enabled,
				Nexus: config.NexusWebhookConf{
					Enabled: &enabled,
					URL:     "http://nexus-webhook.local",
					Auth:    config.NexusWebhookAuthConf{APIKey: "key", Authorization: "Bearer token"},
				},
			},
		},
		ModelStores: svc.ModelStores{
			TaskRepo:          &uploadTestTaskRepo{task: types.Task{ID: "task-1", WorkItemID: "work-item-1", AgentID: "agent-1"}},
			WorkItemsModel:    &taskArtifactWorkItemsModel{item: &model.WorkItems{Id: "work-item-1", WorkItemType: "bug"}},
			BugWorkItemsModel: &submittedBugWorkItemsModel{bugID: "bug-1", workItemIDs: []string{"work-item-1"}},
			BugsModel: &taskArtifactBugsModel{bug: &model.Bugs{
				Id:                "bug-1",
				PrimaryBusinessId: "business-1",
			}},
		},
		SpaceIDQueryRepo: &taskArtifactSpaceQuery{spaceID: "space-business-1"},
		TaskArtifactRepo: artifactRepo,
		StorageClient:    storageClient,
		NexusClient: nexus.NewClient(nexus.Config{
			BaseURL:   server.URL,
			APIPrefix: "/v1",
			APIKey:    "key",
			APIToken:  "token",
		}),
	}

	NewTaskArtifactLogic(context.Background(), svcCtx).importSubmittedBugArtifactsToNexus("task-1", []string{"submitted"})

	select {
	case <-requestSeen:
	default:
		t.Fatal("expected direct Nexus import while Nexus is enabled")
	}
	if storageClient.key != "artifact.md" {
		t.Fatalf("storage object key = %q, want artifact.md", storageClient.key)
	}
}

func TestImportSubmittedBugArtifactsNoopsWhenTaskIsNotBugBacked(t *testing.T) {
	t.Parallel()

	artifactRepo := &submittedBugArtifactRepo{records: map[string]repo.ArtifactRecord{
		"submitted": {
			ID:           "submitted",
			TaskID:       "task-1",
			WorkItemID:   "work-item-1",
			ArtifactType: "DRAFT",
			ObjectKey:    "submitted.md",
			CreatedAt:    200,
			UpdatedAt:    200,
			CreatedBy:    "agent-1",
		},
	}}
	bugLinks := &submittedBugWorkItemsModel{bugID: "unexpected-bug"}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			TaskRepo:          &uploadTestTaskRepo{task: types.Task{ID: "task-1", WorkItemID: "work-item-1", AgentID: "agent-1"}},
			WorkItemsModel:    &taskArtifactWorkItemsModel{item: &model.WorkItems{Id: "work-item-1", WorkItemType: "requirement", RequirementId: "requirement-1"}},
			BugWorkItemsModel: bugLinks,
		},
		TaskArtifactRepo: artifactRepo,
	}

	NewTaskArtifactLogic(context.Background(), svcCtx).importSubmittedBugArtifactsToNexus("task-1", []string{"submitted"})

	if len(artifactRepo.updates) != 0 {
		t.Fatalf("updates len = %d, want 0 for non-bug task", len(artifactRepo.updates))
	}
	if len(artifactRepo.ensureCalls) != 0 {
		t.Fatalf("ensure calls = %d, want 0 for non-bug task", len(artifactRepo.ensureCalls))
	}
	if bugLinks.findBugCalls != 0 {
		t.Fatalf("Bug lookup calls = %d, want 0 for requirement WorkItem submission", bugLinks.findBugCalls)
	}
}

func newMultipartFileHeader(t *testing.T, fileName, content string) *multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatalf("create multipart file: %v", err)
	}
	if _, err := io.Copy(part, bytes.NewBufferString(content)); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, "/", &body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if err := req.ParseMultipartForm(1024); err != nil {
		t.Fatalf("parse multipart form: %v", err)
	}
	_, header, err := req.FormFile("file")
	if err != nil {
		t.Fatalf("form file: %v", err)
	}
	return header
}

type uploadTestStorageClient struct{}

func (uploadTestStorageClient) Put(_ context.Context, input storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{
		Provider:    "s3",
		Bucket:      "bucket-1",
		Key:         input.Key,
		ContentType: input.ContentType,
		SizeBytes:   int64(len(input.Body)),
		Checksum:    "checksum-1",
	}, nil
}

func (uploadTestStorageClient) Get(context.Context, string) ([]byte, error) {
	return nil, fmt.Errorf("unexpected Get")
}

func (uploadTestStorageClient) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, fmt.Errorf("unexpected List")
}

func (uploadTestStorageClient) SignURL(_ context.Context, key string, _ int) (string, error) {
	return "https://storage.example/" + strings.TrimPrefix(key, "/"), nil
}

func (uploadTestStorageClient) SignDownloadURL(_ context.Context, key string, _ int, _, _ string) (string, error) {
	return "https://storage.example/" + strings.TrimPrefix(key, "/"), nil
}

type submittedBugStorageClient struct {
	body []byte
	key  string
}

func (*submittedBugStorageClient) Put(context.Context, storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, fmt.Errorf("unexpected Put")
}

func (c *submittedBugStorageClient) Get(_ context.Context, key string) ([]byte, error) {
	c.key = key
	return c.body, nil
}

func (*submittedBugStorageClient) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, fmt.Errorf("unexpected List")
}

func (*submittedBugStorageClient) SignURL(_ context.Context, key string, _ int) (string, error) {
	return "https://storage.example/" + strings.TrimPrefix(key, "/"), nil
}

func (*submittedBugStorageClient) SignDownloadURL(_ context.Context, key string, _ int, _, _ string) (string, error) {
	return "https://storage.example/" + strings.TrimPrefix(key, "/"), nil
}

type uploadTestTaskRepo struct {
	task types.Task
}

func (r *uploadTestTaskRepo) Get(context.Context, string) (types.Task, error) {
	return r.task, nil
}

func (*uploadTestTaskRepo) UpdateStatus(context.Context, string, string, string) (types.Task, error) {
	return types.Task{}, fmt.Errorf("unexpected UpdateStatus")
}

func (*uploadTestTaskRepo) Complete(context.Context, string, string, string, []string, map[string]any) (types.Task, error) {
	return types.Task{}, fmt.Errorf("unexpected Complete")
}

type uploadTestArtifactRepo struct {
	existing          repo.ArtifactRecord
	createRecord      repo.ArtifactRecord
	createCalled      bool
	createInput       repo.CreateArtifactInput
	replaceCalled     bool
	replaceArtifactID string
	replaceInput      repo.CreateArtifactInput
	ensureCalls       []uploadTestEnsureCall
}

type uploadTestEnsureCall struct {
	record    repo.ArtifactRecord
	context   repo.ArtifactWebhookContext
	eventType string
}

func (r *uploadTestArtifactRepo) Create(_ context.Context, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	r.createCalled = true
	r.createInput = input
	if r.createRecord.ID == "" {
		return repo.ArtifactRecord{}, fmt.Errorf("unexpected Create")
	}
	out := r.createRecord
	out.TaskID = firstNonEmpty(out.TaskID, input.TaskID)
	out.RequirementNodeID = firstNonEmpty(out.RequirementNodeID, input.RequirementNodeID)
	out.WorkItemID = firstNonEmpty(out.WorkItemID, input.WorkItemID)
	out.StorageObjectID = firstNonEmpty(out.StorageObjectID, "storage-1")
	out.ObjectKey = firstNonEmpty(out.ObjectKey, input.Object.Key)
	out.Bucket = firstNonEmpty(out.Bucket, input.Object.Bucket)
	out.Format = firstNonEmpty(out.Format, input.Format)
	out.MimeType = firstNonEmpty(out.MimeType, input.MimeType)
	out.FileName = firstNonEmpty(out.FileName, input.FileName)
	out.Title = firstNonEmpty(out.Title, input.Title)
	out.SizeBytes = input.Object.SizeBytes
	out.ChecksumSHA256 = firstNonEmpty(out.ChecksumSHA256, input.Object.Checksum)
	out.ArtifactType = firstNonEmpty(out.ArtifactType, "DRAFT")
	return out, nil
}

func (r *uploadTestArtifactRepo) ReplaceContent(_ context.Context, artifactID string, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	r.replaceCalled = true
	r.replaceArtifactID = artifactID
	r.replaceInput = input
	return repo.ArtifactRecord{
		ID:                artifactID,
		TaskID:            input.TaskID,
		RequirementNodeID: input.RequirementNodeID,
		WorkItemID:        input.WorkItemID,
		StorageObjectID:   "storage-1",
		ObjectKey:         input.Object.Key,
		Bucket:            input.Object.Bucket,
		Format:            input.Format,
		MimeType:          input.MimeType,
		FileName:          input.FileName,
		Title:             input.Title,
		SizeBytes:         input.Object.SizeBytes,
		ChecksumSHA256:    input.Object.Checksum,
		ArtifactType:      firstNonEmpty(input.ArtifactType, "DRAFT"),
	}, nil
}

func (*uploadTestArtifactRepo) UpdateArtifactType(context.Context, string, string, string, ...repo.ArtifactWebhookContext) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected UpdateArtifactType")
}

func (*uploadTestArtifactRepo) Delete(context.Context, string, string, ...repo.ArtifactWebhookContext) error {
	return fmt.Errorf("unexpected Delete")
}

func (r *uploadTestArtifactRepo) Find(_ context.Context, artifactID string) (repo.ArtifactRecord, error) {
	if artifactID != r.existing.ID {
		return repo.ArtifactRecord{}, repo.ErrTaskNotFound
	}
	return r.existing, nil
}

func (*uploadTestArtifactRepo) ListByTask(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTask")
}

func (*uploadTestArtifactRepo) ListByNode(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByNode")
}

func (*uploadTestArtifactRepo) ListByIDs(context.Context, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByIDs")
}

func (*uploadTestArtifactRepo) ListByTaskAndFileNames(context.Context, string, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTaskAndFileNames")
}

func (*uploadTestArtifactRepo) ListByWorkItem(context.Context, string, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByWorkItem")
}

func (*uploadTestArtifactRepo) CountActiveByTaskAndIDs(context.Context, string, []string) (int, error) {
	return 0, fmt.Errorf("unexpected CountActiveByTaskAndIDs")
}

func (r *uploadTestArtifactRepo) EnsureWebhookEvent(_ context.Context, record repo.ArtifactRecord, context repo.ArtifactWebhookContext, eventType string) error {
	r.ensureCalls = append(r.ensureCalls, uploadTestEnsureCall{record: record, context: context, eventType: eventType})
	return nil
}

type demoteTestTaskArtifactsModel struct {
	rows         []*model.TaskArtifact
	workItemIDs  []string
	artifactType string
}

func (*demoteTestTaskArtifactsModel) Insert(context.Context, *model.TaskArtifact) error {
	return fmt.Errorf("unexpected Insert")
}

func (*demoteTestTaskArtifactsModel) UpdateContent(context.Context, *model.TaskArtifact) error {
	return fmt.Errorf("unexpected UpdateContent")
}

func (*demoteTestTaskArtifactsModel) SoftDelete(context.Context, string, string) error {
	return fmt.Errorf("unexpected SoftDelete")
}

func (*demoteTestTaskArtifactsModel) FindOne(context.Context, string) (*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindOne")
}

func (*demoteTestTaskArtifactsModel) FindActiveByTask(context.Context, string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByTask")
}

func (*demoteTestTaskArtifactsModel) FindActiveByNode(context.Context, string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByNode")
}

func (*demoteTestTaskArtifactsModel) FindActiveByIDs(context.Context, []string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByIDs")
}

func (*demoteTestTaskArtifactsModel) FindActiveByTaskAndFileNames(context.Context, string, []string) ([]*model.TaskArtifact, error) {
	return nil, fmt.Errorf("unexpected FindActiveByTaskAndFileNames")
}

func (m *demoteTestTaskArtifactsModel) FindActiveByWorkItemID(ctx context.Context, workItemID, artifactType string) ([]*model.TaskArtifact, error) {
	return m.FindActiveByWorkItemIDs(ctx, []string{workItemID}, artifactType)
}

func (m *demoteTestTaskArtifactsModel) FindActiveByWorkItemIDs(_ context.Context, workItemIDs []string, artifactType string) ([]*model.TaskArtifact, error) {
	m.workItemIDs = workItemIDs
	m.artifactType = artifactType
	return m.rows, nil
}

func (*demoteTestTaskArtifactsModel) UpdateArtifactType(context.Context, string, string, string) error {
	return fmt.Errorf("unexpected UpdateArtifactType")
}

func (*demoteTestTaskArtifactsModel) CountActiveByTaskAndIDs(context.Context, string, []string) (int, error) {
	return 0, fmt.Errorf("unexpected CountActiveByTaskAndIDs")
}

type demoteTestArtifactRepo struct {
	updates []demoteTestArtifactUpdate
}

type demoteTestArtifactUpdate struct {
	artifactID   string
	artifactType string
	updatedBy    string
	contexts     []repo.ArtifactWebhookContext
}

func (*demoteTestArtifactRepo) Create(context.Context, repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected Create")
}

func (*demoteTestArtifactRepo) ReplaceContent(context.Context, string, repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected ReplaceContent")
}

func (r *demoteTestArtifactRepo) UpdateArtifactType(_ context.Context, artifactID, artifactType, updatedBy string, webhookContext ...repo.ArtifactWebhookContext) (repo.ArtifactRecord, error) {
	r.updates = append(r.updates, demoteTestArtifactUpdate{artifactID: artifactID, artifactType: artifactType, updatedBy: updatedBy, contexts: webhookContext})
	return repo.ArtifactRecord{ID: artifactID, ArtifactType: artifactType}, nil
}

func (*demoteTestArtifactRepo) Delete(context.Context, string, string, ...repo.ArtifactWebhookContext) error {
	return fmt.Errorf("unexpected Delete")
}

func (*demoteTestArtifactRepo) Find(context.Context, string) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected Find")
}

func (*demoteTestArtifactRepo) ListByTask(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTask")
}

func (*demoteTestArtifactRepo) ListByNode(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByNode")
}

func (*demoteTestArtifactRepo) ListByIDs(context.Context, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByIDs")
}

func (*demoteTestArtifactRepo) ListByTaskAndFileNames(context.Context, string, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTaskAndFileNames")
}

func (*demoteTestArtifactRepo) ListByWorkItem(context.Context, string, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByWorkItem")
}

func (*demoteTestArtifactRepo) CountActiveByTaskAndIDs(context.Context, string, []string) (int, error) {
	return 0, fmt.Errorf("unexpected CountActiveByTaskAndIDs")
}

type submittedBugArtifactRepo struct {
	records     map[string]repo.ArtifactRecord
	updates     []demoteTestArtifactUpdate
	ensureCalls []uploadTestEnsureCall
	updateErr   error
	ensureErr   error
}

func (*submittedBugArtifactRepo) Create(context.Context, repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected Create")
}

func (*submittedBugArtifactRepo) ReplaceContent(context.Context, string, repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{}, fmt.Errorf("unexpected ReplaceContent")
}

func (r *submittedBugArtifactRepo) UpdateArtifactType(_ context.Context, artifactID, artifactType, updatedBy string, webhookContext ...repo.ArtifactWebhookContext) (repo.ArtifactRecord, error) {
	if r.updateErr != nil {
		return repo.ArtifactRecord{}, r.updateErr
	}
	r.updates = append(r.updates, demoteTestArtifactUpdate{artifactID: artifactID, artifactType: artifactType, updatedBy: updatedBy, contexts: webhookContext})
	record := r.records[artifactID]
	if strings.TrimSpace(record.ID) == "" {
		record = repo.ArtifactRecord{ID: artifactID}
	}
	record.ArtifactType = artifactType
	r.records[artifactID] = record
	return record, nil
}

func (*submittedBugArtifactRepo) Delete(context.Context, string, string, ...repo.ArtifactWebhookContext) error {
	return fmt.Errorf("unexpected Delete")
}

func (r *submittedBugArtifactRepo) Find(_ context.Context, artifactID string) (repo.ArtifactRecord, error) {
	record := r.records[artifactID]
	if strings.TrimSpace(record.ID) == "" {
		return repo.ArtifactRecord{}, repo.ErrTaskNotFound
	}
	return record, nil
}

func (*submittedBugArtifactRepo) ListByTask(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTask")
}

func (*submittedBugArtifactRepo) ListByNode(context.Context, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByNode")
}

func (*submittedBugArtifactRepo) ListByIDs(context.Context, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByIDs")
}

func (*submittedBugArtifactRepo) ListByTaskAndFileNames(context.Context, string, []string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByTaskAndFileNames")
}

func (*submittedBugArtifactRepo) ListByWorkItem(context.Context, string, string) ([]repo.ArtifactRecord, error) {
	return nil, fmt.Errorf("unexpected ListByWorkItem")
}

func (*submittedBugArtifactRepo) CountActiveByTaskAndIDs(context.Context, string, []string) (int, error) {
	return 0, fmt.Errorf("unexpected CountActiveByTaskAndIDs")
}

func (r *submittedBugArtifactRepo) EnsureWebhookEvent(_ context.Context, record repo.ArtifactRecord, context repo.ArtifactWebhookContext, eventType string) error {
	r.ensureCalls = append(r.ensureCalls, uploadTestEnsureCall{record: record, context: context, eventType: eventType})
	return r.ensureErr
}

type submittedBugWorkItemsModel struct {
	model.BugWorkItemsModel
	bugID        string
	workItemIDs  []string
	findBugCalls int
}

type taskArtifactWorkItemsModel struct {
	model.WorkItemsModel
	item  *model.WorkItems
	err   error
	calls int
}

func (m *taskArtifactWorkItemsModel) FindOne(context.Context, string) (*model.WorkItems, error) {
	m.calls++
	return m.item, m.err
}

type taskArtifactRequirementsModel struct {
	model.RequirementsModel
	row        *model.Requirements
	findErr    error
	spaceID    string
	spaceErr   error
	spaceCalls int
}

func (m *taskArtifactRequirementsModel) FindOne(context.Context, string) (*model.Requirements, error) {
	return m.row, m.findErr
}

func (m *taskArtifactRequirementsModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	m.spaceCalls++
	return m.spaceID, m.spaceErr
}

type taskArtifactProjectsModel struct {
	model.ProjectsModel
	spaceID    string
	spaceErr   error
	spaceCalls int
}

func (m *taskArtifactProjectsModel) GetSpaceIDByProjectID(context.Context, string) (string, error) {
	m.spaceCalls++
	return m.spaceID, m.spaceErr
}

type taskArtifactBugsModel struct {
	model.BugsModel
	bug *model.Bugs
}

func (m *taskArtifactBugsModel) FindOne(context.Context, string) (*model.Bugs, error) {
	return m.bug, nil
}

type taskArtifactSpaceQuery struct {
	repo.SpaceIDQueryRepo
	spaceID    string
	businessID string
}

func (m *taskArtifactSpaceQuery) GetSpaceIDByBusinessID(_ context.Context, businessID string) (string, error) {
	m.businessID = businessID
	return m.spaceID, nil
}

func (m *submittedBugWorkItemsModel) FindBugIDByWorkItemID(context.Context, string) (string, error) {
	m.findBugCalls++
	return m.bugID, nil
}

func (m *submittedBugWorkItemsModel) FindWorkItemIDs(context.Context, string) ([]string, error) {
	return m.workItemIDs, nil
}
