package logic

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

const agentArtifactsWorkItemID = "27e320c8-09ba-48e2-aed4-badca707357c"

type agentRequirementArtifactsModel struct {
	model.TaskArtifactsModel
	t                *testing.T
	documents, tasks []*model.TaskArtifact
	documentErr      error
	documentCalls    int
	taskFilters      []string
}

func (m *agentRequirementArtifactsModel) FindActiveRequirementDocuments(_ context.Context, id string) ([]*model.TaskArtifact, error) {
	m.t.Helper()
	if id != agentRefRequirementUUID {
		m.t.Fatalf("unexpected requirement: %s", id)
	}
	m.documentCalls++
	return m.documents, m.documentErr
}

func (m *agentRequirementArtifactsModel) FindActiveByWorkItemIDs(_ context.Context, ids []string, filter string) ([]*model.TaskArtifact, error) {
	m.t.Helper()
	if !reflect.DeepEqual(ids, []string{agentArtifactsWorkItemID}) {
		m.t.Fatalf("unexpected work item ids: %v", ids)
	}
	m.taskFilters = append(m.taskFilters, filter)
	var out []*model.TaskArtifact
	for _, row := range m.tasks {
		if filter == "" || row.ArtifactType == filter {
			out = append(out, row)
		}
	}
	return out, nil
}

func (m *agentRequirementArtifactsModel) FindActiveByWorkItemID(ctx context.Context, id, filter string) ([]*model.TaskArtifact, error) {
	return m.FindActiveByWorkItemIDs(ctx, []string{id}, filter)
}

type agentRequirementArtifactsWorkItems struct {
	model.WorkItemsModel
	ids []string
}

func (m *agentRequirementArtifactsWorkItems) FindIDsByRequirementID(context.Context, string) ([]string, error) {
	return m.ids, nil
}

func (m *agentRequirementArtifactsWorkItems) FindOne(context.Context, string) (*model.WorkItems, error) {
	return &model.WorkItems{Id: agentArtifactsWorkItemID, RequirementId: agentRefRequirementUUID}, nil
}

func newAgentRequirementArtifactsLogic(t *testing.T, hasWorkItems bool) (*AgentMCPLogic, *agentRequirementArtifactsModel) {
	t.Helper()
	l, _ := newAgentRequirementRefLogic(t, &model.Requirements{
		Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo, Extra: "{}",
	})
	artifacts := &agentRequirementArtifactsModel{t: t}
	workItems := &agentRequirementArtifactsWorkItems{}
	if hasWorkItems {
		workItems.ids = []string{agentArtifactsWorkItemID}
	}
	l.svcCtx.TaskArtifactsModel = artifacts
	l.svcCtx.WorkItemsModel = workItems
	return l, artifacts
}

func TestAgentRequirementArtifactsIncludesDirectDocumentsWithoutWorkItems(t *testing.T) {
	l, artifacts := newAgentRequirementArtifactsLogic(t, false)
	createdAt := time.Date(2026, 11, 4, 5, 27, 15, 0, time.UTC)
	artifacts.documents = []*model.TaskArtifact{{
		Id: "a1e75514-c45a-4e25-b716-d5202163817e", RequirementId: agentRefRequirementUUID,
		Title:        sql.NullString{String: "充值提币查询类后台迁移3期", Valid: true},
		ArtifactKind: "LINK", ArtifactType: "FINAL", Format: "link", MimeType: "text/uri-list", CreatedAt: createdAt,
	}, {
		Id: "file-1", RequirementId: agentRefRequirementUUID, ArtifactKind: "FILE", ArtifactType: "FINAL",
		FileName: sql.NullString{String: "notes.md", Valid: true}, Format: "markdown",
	}}
	result, err := l.ListRequirementArtifacts(&types.AgentRequirementArtifactsRequest{RequirementID: agentRefRequirementNo})
	if err != nil {
		t.Fatal(err)
	}
	if result.RequirementID != agentRefRequirementUUID || result.Total != 2 || len(result.Artifacts) != 2 {
		t.Fatalf("direct requirement documents missing: %+v", result)
	}
	link := result.Artifacts[0]
	if link.ID != artifacts.documents[0].Id || link.Name != artifacts.documents[0].Title.String || link.ArtifactKind != "LINK" || link.CreatedAt != createdAt.Format(time.RFC3339) || link.WorkItemID != "" {
		t.Fatalf("incorrect link projection: %+v", link)
	}
	if result.Artifacts[1].Name != "notes.md" || result.Artifacts[1].ArtifactKind != "FILE" {
		t.Fatalf("incorrect file projection: %+v", result.Artifacts[1])
	}
	// The listed link must remain readable through the existing artifact.get path.
	l.svcCtx.TaskArtifactRepo = &agentArtifactRepository{record: repo.ArtifactRecord{
		ID: link.ID, RequirementID: agentRefRequirementUUID, ArtifactKind: "LINK", SourceURL: "https://example.com/wiki/prd",
	}}
	got, err := l.GetArtifact(link.ID, "auto")
	if err != nil || got.SourceURL != "https://example.com/wiki/prd" {
		t.Fatalf("listed link cannot be read: %+v, %v", got, err)
	}
}

func TestAgentRequirementArtifactsPreservesWorkItemAndTypeFilters(t *testing.T) {
	for _, tc := range []struct {
		name, workItemID, artifactType string
		wantIDs                        []string
		wantDocuments                  int
	}{
		{name: "all", wantIDs: []string{"task-final", "task-input", "requirement-final"}, wantDocuments: 1},
		{name: "final", artifactType: " FINAL ", wantIDs: []string{"task-final", "requirement-final"}, wantDocuments: 1},
		{name: "input", artifactType: "WORK_ITEM_INPUT", wantIDs: []string{"task-input"}},
		{name: "work item", workItemID: agentArtifactsWorkItemID, wantIDs: []string{"task-final", "task-input"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, artifacts := newAgentRequirementArtifactsLogic(t, true)
			artifacts.documents = []*model.TaskArtifact{{Id: "requirement-final", ArtifactType: "FINAL"}}
			artifacts.tasks = []*model.TaskArtifact{{Id: "task-final", ArtifactType: "FINAL"}, {Id: "task-input", ArtifactType: "WORK_ITEM_INPUT"}}
			got, err := l.ListRequirementArtifacts(&types.AgentRequirementArtifactsRequest{
				RequirementID: agentRefRequirementUUID, WorkItemID: tc.workItemID, ArtifactType: tc.artifactType,
			})
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, artifact := range got.Artifacts {
				ids = append(ids, artifact.ID)
			}
			if !reflect.DeepEqual(ids, tc.wantIDs) || got.Total != len(ids) || artifacts.documentCalls != tc.wantDocuments {
				t.Fatalf("ids=%v total=%d document calls=%d, want %v / %d", ids, got.Total, artifacts.documentCalls, tc.wantIDs, tc.wantDocuments)
			}
		})
	}
}

func TestAgentRequirementArtifactsPropagatesDocumentReadFailure(t *testing.T) {
	l, artifacts := newAgentRequirementArtifactsLogic(t, false)
	artifacts.documentErr = errors.New("document database unavailable")
	got, err := l.ListRequirementArtifacts(&types.AgentRequirementArtifactsRequest{RequirementID: agentRefRequirementUUID})
	if !errors.Is(err, artifacts.documentErr) || got != nil {
		t.Fatalf("must not return a false empty success: %+v, %v", got, err)
	}
}

func TestAgentRequirementArtifactsChecksPermissionBeforeListing(t *testing.T) {
	l, artifacts := newAgentRequirementArtifactsLogic(t, false)
	l.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "unrelated-user")
	l.lifecycle = NewLifecycleAPILogic(l.ctx, l.svcCtx)
	if _, err := l.ListRequirementArtifacts(&types.AgentRequirementArtifactsRequest{RequirementID: agentRefRequirementUUID}); err == nil || artifacts.documentCalls != 0 {
		t.Fatalf("unrelated user must not list documents: err=%v calls=%d", err, artifacts.documentCalls)
	}
}

func TestAgentRequirementArtifactsDirectLinkGet(t *testing.T) {
	for _, tc := range []struct {
		name, userID string
		allowed      bool
	}{
		{name: "owner", userID: "owner", allowed: true},
		{name: "unrelated", userID: "unrelated-user"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, _ := newAgentRequirementArtifactsLogic(t, false)
			l.svcCtx.RequirementsModel.(*fakeRequirementsModel).seed(&model.Requirements{
				Id: agentRefRequirementUUID, CreatedBy: sql.NullString{String: "owner", Valid: true}, Extra: "{}",
			})
			l.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, tc.userID)
			l.lifecycle = NewLifecycleAPILogic(l.ctx, l.svcCtx)
			l.svcCtx.TaskArtifactRepo = &agentArtifactRepository{record: repo.ArtifactRecord{
				ID: "a1e75514-c45a-4e25-b716-d5202163817e", RequirementID: agentRefRequirementUUID,
				ArtifactKind: "LINK", SourceURL: "https://example.com/wiki/prd",
			}}
			got, err := l.GetArtifact("a1e75514-c45a-4e25-b716-d5202163817e", "auto")
			if tc.allowed {
				if err != nil || got.SourceURL != "https://example.com/wiki/prd" {
					t.Fatalf("requirement owner cannot read link: %+v, %v", got, err)
				}
			} else if !errors.Is(err, ErrAgentArtifactNotFound) || got != nil {
				t.Fatalf("unrelated user must not read link: %+v, %v", got, err)
			}
		})
	}
}
