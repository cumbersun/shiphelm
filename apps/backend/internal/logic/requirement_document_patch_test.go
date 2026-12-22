package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// requirementDocumentPatchRepo 模拟需求级文档（无节点、无任务、无工作项）的读取与正文替换。
type requirementDocumentPatchRepo struct {
	repo.TaskArtifactRepository
	record   repo.ArtifactRecord
	replaced *repo.CreateArtifactInput
}

func (r *requirementDocumentPatchRepo) Find(context.Context, string) (repo.ArtifactRecord, error) {
	return r.record, nil
}

func (r *requirementDocumentPatchRepo) ReplaceContent(_ context.Context, artifactID string, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	r.replaced = &input
	return repo.ArtifactRecord{ID: artifactID, FileName: input.FileName, Format: input.Format, MimeType: input.MimeType, SizeBytes: input.Object.SizeBytes}, nil
}

func TestPatchRequirementLevelDocument(t *testing.T) {
	document := repo.ArtifactRecord{ID: "doc-1", RequirementID: "req-1", CreatedBy: "uploader", FileName: "notes.md", Title: "notes.md", Format: "markdown", ArtifactKind: "FILE", ObjectKey: "artifact/notes.md"}
	for _, tc := range []struct {
		name    string
		user    string
		admin   bool
		mutate  func(*repo.ArtifactRecord)
		wantErr func(error) bool
	}{
		{name: "uploader edits own document", user: "uploader"},
		{name: "system admin edits document", user: "admin", admin: true},
		{name: "other user cannot edit", user: "someone", wantErr: func(err error) bool { return errors.Is(err, ErrPermRequirementDocumentEdit) }},
		{name: "anonymous cannot edit", user: "", wantErr: func(err error) bool { return errors.Is(err, ErrPermRequirementDocumentEdit) }},
		{name: "document of another requirement", user: "uploader", mutate: func(r *repo.ArtifactRecord) { r.RequirementID = "req-2" },
			wantErr: func(err error) bool { return err != nil && err.Error() == "artifact not found" }},
		{name: "work item document is not requirement level", user: "uploader", mutate: func(r *repo.ArtifactRecord) { r.WorkItemID = "wi-1" },
			wantErr: func(err error) bool { return err != nil && err.Error() == "artifact not found" }},
		{name: "link content is immutable", user: "uploader", mutate: func(r *repo.ArtifactRecord) { r.ArtifactKind = types.ArtifactKindLink },
			wantErr: func(err error) bool { return err != nil && err.Error() == "link artifact content is immutable" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := document
			if tc.mutate != nil {
				tc.mutate(&record)
			}
			repository := &requirementDocumentPatchRepo{record: record}
			service := &svc.ServiceContext{
				ModelStores:      svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{row: &model.Requirements{Id: "req-1"}}},
				TaskArtifactRepo: repository,
				StorageClient:    uploadTestStorageClient{},
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.user)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.admin})

			resp, err := NewLifecycleAPILogic(ctx, service).PatchRequirementArtifact("req-1", "doc-1", types.PatchArtifactRequest{Content: "# 新正文\n", Format: "markdown", Title: "notes.md"})

			if tc.wantErr != nil {
				if !tc.wantErr(err) || repository.replaced != nil {
					t.Fatalf("expected rejection before write, err=%v replaced=%v", err, repository.replaced != nil)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if repository.replaced == nil || repository.replaced.Object.Key != "artifact/notes.md" || repository.replaced.Object.SizeBytes != int64(len("# 新正文\n")) {
				t.Fatalf("content not written to the document object: %+v", repository.replaced)
			}
			if repository.replaced.TaskID != "" || repository.replaced.RequirementNodeID != "" || repository.replaced.CreatedBy != "uploader" {
				t.Fatalf("requirement-level ownership changed: %+v", repository.replaced)
			}
			if resp == nil || resp.ArtifactID != "doc-1" || resp.Format != "markdown" {
				t.Fatalf("unexpected response: %+v", resp)
			}
		})
	}
}
