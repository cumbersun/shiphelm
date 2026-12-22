package logic

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type requirementLinkRepo struct {
	repo.TaskArtifactRepository
	input repo.CreateLinkArtifactInput
	calls int
}

func (r *requirementLinkRepo) CreateLink(_ context.Context, input repo.CreateLinkArtifactInput) (repo.ArtifactRecord, error) {
	r.input = input
	r.calls++
	return repo.ArtifactRecord{ID: "link-1", Title: input.Title, Format: "link", ArtifactKind: "LINK", SourceURL: input.SourceURL}, nil
}
func (r *requirementLinkRepo) Find(_ context.Context, _ string) (repo.ArtifactRecord, error) {
	return repo.ArtifactRecord{ID: "link-1", RequirementID: r.input.RequirementID, ArtifactKind: "LINK", SourceURL: r.input.SourceURL}, nil
}

func TestRequirementLinkScope(t *testing.T) {
	for _, tc := range []struct {
		name, user, node, kind, url string
		wantError                   bool
	}{
		{"requirement link", "owner", "", "FINAL", "https://example.com/doc", false},
		{"mindmap fragment", "owner", "", "FINAL", "https://gtglobal.jp.larksuite.com/mindnotes/D6a1bhBYBmen7Dnnx7Gj87pgpyd#mindmap", false},
		{"query and fragment", "owner", "", "FINAL", "https://example.com/doc?view=map#section", false},
		{"encoded path hash", "owner", "", "FINAL", "https://example.com/doc%23name?value=%23#section", false},
		{"relative fragment", "owner", "", "FINAL", "/doc#section", true},
		{"invalid escape", "owner", "", "FINAL", "https://example.com/doc%zz#section", true},
		{"no identity", "", "", "FINAL", "https://example.com/doc", true},
		{"node without task", "owner", "node", "FINAL", "https://example.com/doc", true},
		{"input requires task", "owner", "", "WORK_ITEM_INPUT", "https://example.com/doc", true},
		{"unsafe link", "owner", "", "FINAL", "javascript:alert(1)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository := &requirementLinkRepo{}
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{row: &model.Requirements{Id: "req-1", CreatedBy: sql.NullString{String: "owner", Valid: true}}}}, TaskArtifactRepo: repository}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.user)
			_, err := NewLifecycleAPILogic(ctx, service).CreateRequirementArtifactLink("req-1", types.CreateRequirementArtifactLinkRequest{NodeID: tc.node, ArtifactType: tc.kind, Title: "Document", URL: tc.url})
			if tc.wantError {
				if err == nil || repository.calls != 0 {
					t.Fatalf("expected rejection before persistence, err=%v calls=%d", err, repository.calls)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if repository.input.SourceURL != tc.url {
				t.Fatalf("stored URL = %q, want %q", repository.input.SourceURL, tc.url)
			}
			if repository.calls != 1 || repository.input.RequirementID != "req-1" || repository.input.WorkItemID != "" || repository.input.RequirementNodeID != "" || repository.input.TaskID != "" {
				t.Fatalf("unexpected scope: %#v", repository.input)
			}
		})
	}
}

type linkRequirementTasksModel struct{ model.RequirementTasksModel }

func (*linkRequirementTasksModel) FindList(context.Context, model.RequirementTasksFilter, int, int) ([]*model.RequirementTasks, error) {
	return nil, nil
}

func TestWorkItemArtifactLinkScopeUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name, owner, node string
		wantError         bool
	}{
		{"matching task", "req-1", "", false},
		{"other requirement", "other", "", true},
		{"mismatched node", "req-1", "other-node", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository := &requirementLinkRepo{}
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel:     &taskArtifactRequirementsModel{row: &model.Requirements{Id: "req-1"}},
				WorkItemsModel:        &fakeWorkItemsModel{store: map[string]*model.WorkItems{"work-1": {Id: "work-1", RequirementId: tc.owner, RequirementNodeId: "node-1"}}},
				RequirementTasksModel: &linkRequirementTasksModel{},
			}, TaskArtifactRepo: repository}
			_, err := NewLifecycleAPILogic(context.Background(), service).CreateRequirementArtifactLink("req-1", types.CreateRequirementArtifactLinkRequest{WorkItemID: "work-1", NodeID: tc.node, ArtifactType: "FINAL", URL: "https://example.com/doc"})
			if tc.wantError {
				if err == nil || repository.calls != 0 {
					t.Fatalf("expected scope rejection, err=%v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if repository.input.WorkItemID != "work-1" || repository.input.RequirementNodeID != "node-1" {
				t.Fatalf("lost task ownership: %#v", repository.input)
			}
		})
	}
}

func TestWorkItemLarkLinkCanBeSavedWithManualTitleAfterLookupFailure(t *testing.T) {
	repository := &requirementLinkRepo{}
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:     &taskArtifactRequirementsModel{row: &model.Requirements{Id: "req-1"}},
		WorkItemsModel:        &fakeWorkItemsModel{store: map[string]*model.WorkItems{"work-1": {Id: "work-1", RequirementId: "req-1", RequirementNodeId: "node-1"}}},
		RequirementTasksModel: &linkRequirementTasksModel{},
	}, TaskArtifactRepo: repository}
	logic := NewLifecycleAPILogic(context.Background(), service)
	req := types.CreateRequirementArtifactLinkRequest{WorkItemID: "work-1", ArtifactType: "FINAL", URL: "https://test.larksuite.com/wiki/example"}
	if _, err := logic.CreateRequirementArtifactLink("req-1", req); err == nil || repository.calls != 0 {
		t.Fatalf("missing title must try lookup before persistence: %v", err)
	}
	req.Title = "手动名称"
	if _, err := logic.CreateRequirementArtifactLink("req-1", req); err != nil {
		t.Fatal(err)
	}
	if repository.calls != 1 || repository.input.Title != req.Title || repository.input.SourceURL != req.URL || repository.input.WorkItemID != "work-1" {
		t.Fatalf("manual title or task ownership lost: %+v", repository.input)
	}
}
