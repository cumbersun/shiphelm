package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestPublishRequirementWorkItemWebhookEventIncludesNodeRelation(t *testing.T) {
	fake := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: fake}
	now := time.Unix(1800000300, 0).UTC()
	wi := &model.WorkItems{
		Id:                "wi-2",
		RequirementId:     "req-1",
		RequirementNodeId: "node-1",
		WorkItemType:      "requirement",
		Title:             "完成技术方案",
		Status:            "completed",
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := publishWorkItemWebhookEvent(context.Background(), svcCtx, wi, workItemWebhookContext{
		EventType: "work_item.status_changed",
		ProjectID: "project-1",
	}); err != nil {
		t.Fatalf("publish work item webhook: %v", err)
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(fake.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if _, ok := envelope.Payload["projectId"]; ok {
		t.Fatalf("work item payload must not inherit projectId: %#v", envelope.Payload)
	}
	if metadata, ok := envelope.Payload["metadata"].(map[string]any); ok {
		if _, exists := metadata["codriveProjectId"]; exists {
			t.Fatalf("work item metadata must not inherit codriveProjectId: %#v", metadata)
		}
	}
	if envelope.Scope["nodeId"] != "node-1" || envelope.Scope["requirementId"] != "req-1" {
		t.Fatalf("unexpected scope: %#v", envelope.Scope)
	}
	if _, ok := envelope.Scope["projectId"]; ok {
		t.Fatalf("work item envelope must not expose routing projectId: %#v", envelope.Scope)
	}
	if envelope.Scope["routingProjectId"] != "project-1" {
		t.Fatalf("work item envelope lost routing-only project id: %#v", envelope.Scope)
	}
	body, err := webhook.TransformNexusPreset(envelope, nil)
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["nexusEventType"] != "ticket.status_changed" {
		t.Fatalf("unexpected nexus projection: %#v", body)
	}
	relations := body["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["targetType"] != "requirement_node" || relations[0].(map[string]any)["targetId"] != "node-1" {
		t.Fatalf("unexpected node relation: %#v", relations[0])
	}
}

type workItemWebhookRequirementsModel struct {
	model.RequirementsModel
	spaceID string
}

func (m *workItemWebhookRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, _ string) (string, error) {
	return m.spaceID, nil
}

type workItemWebhookBugsModel struct {
	model.BugsModel
	bug *model.Bugs
}

func (m *workItemWebhookBugsModel) FindOne(_ context.Context, _ string) (*model.Bugs, error) {
	return m.bug, nil
}

type workItemWebhookSpaceQuery struct {
	repo.SpaceIDQueryRepo
	spaceID string
}

func (m *workItemWebhookSpaceQuery) GetSpaceIDByBusinessID(_ context.Context, _ string) (string, error) {
	return m.spaceID, nil
}

type lifecycleBugLookupGuard struct {
	model.BugWorkItemsModel
	calls int
}

func (m *lifecycleBugLookupGuard) FindBugIDByWorkItemID(context.Context, string) (string, error) {
	m.calls++
	return "bug-unexpected", nil
}

type workItemWebhookBugLinks struct {
	model.BugWorkItemsModel
	bugID string
}

func (m *workItemWebhookBugLinks) FindBugIDByWorkItemID(context.Context, string) (string, error) {
	return m.bugID, nil
}

func TestPublishRequirementWorkItemWebhookEventCarriesSpaceWithoutProject(t *testing.T) {
	fake := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: fake,
		ModelStores: svc.ModelStores{
			RequirementsModel: &workItemWebhookRequirementsModel{spaceID: "space-1"},
		},
	}
	now := time.Unix(1800000301, 0).UTC()
	wi := &model.WorkItems{
		Id:                "wi-space-1",
		RequirementId:     "req-1",
		RequirementNodeId: "node-1",
		WorkItemType:      "requirement",
		Title:             "完成技术方案",
		Status:            "pending",
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := publishWorkItemWebhookEvent(context.Background(), svcCtx, wi, workItemWebhookContext{EventType: "work_item.created"}); err != nil {
		t.Fatalf("publish work item webhook: %v", err)
	}
	if len(fake.events) != 1 {
		t.Fatalf("events = %d, want 1", len(fake.events))
	}
	if fake.events[0].ScopeType != "space" || fake.events[0].ScopeID != "space-1" {
		t.Fatalf("event scope = %s/%s, want space/space-1", fake.events[0].ScopeType, fake.events[0].ScopeID)
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(fake.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if envelope.Scope["spaceId"] != "space-1" || envelope.Payload["spaceId"] != "space-1" {
		t.Fatalf("Space must be present in the WorkItem envelope: scope=%#v payload=%#v", envelope.Scope, envelope.Payload)
	}
	if _, ok := envelope.Scope["projectId"]; ok {
		t.Fatalf("Project must not be present in the WorkItem envelope: %#v", envelope.Scope)
	}
	if _, ok := envelope.Payload["projectId"]; ok {
		t.Fatalf("Project must not be present in the WorkItem payload: %#v", envelope.Payload)
	}
}

func TestPublishBugWorkItemWebhookEventResolvesSpaceFromParentBug(t *testing.T) {
	fake := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: fake,
		ModelStores: svc.ModelStores{
			BugsModel: &workItemWebhookBugsModel{bug: &model.Bugs{Id: "bug-1", PrimaryBusinessId: "business-1"}},
		},
		SpaceIDQueryRepo: &workItemWebhookSpaceQuery{spaceID: "space-bug-1"},
	}
	now := time.Unix(1800000302, 0).UTC()
	wi := &model.WorkItems{
		Id:           "wi-bug-1",
		WorkItemType: "bug",
		Title:        "修复缺陷",
		Status:       "pending",
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := publishWorkItemWebhookEvent(context.Background(), svcCtx, wi, workItemWebhookContext{
		EventType: "work_item.created",
		BugID:     "bug-1",
	}); err != nil {
		t.Fatalf("publish bug work item webhook: %v", err)
	}
	if len(fake.events) != 1 || fake.events[0].ScopeType != "space" || fake.events[0].ScopeID != "space-bug-1" {
		t.Fatalf("event scope = %#v, want space/space-bug-1", fake.events)
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(fake.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if envelope.Scope["spaceId"] != "space-bug-1" || envelope.Scope["bugId"] != "bug-1" {
		t.Fatalf("unexpected bug work item scope: %#v", envelope.Scope)
	}
	if _, ok := envelope.Scope["projectId"]; ok {
		t.Fatalf("Project must not be present in the Bug WorkItem envelope: %#v", envelope.Scope)
	}
}

func TestPublishBugWorkItemWebhookEventIgnoresConflictingTaskSpace(t *testing.T) {
	fake := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: fake,
		ModelStores: svc.ModelStores{
			BugsModel: &workItemWebhookBugsModel{bug: &model.Bugs{
				Id:                "bug-conflict",
				RequirementId:     sql.NullString{String: "requirement-1", Valid: true},
				ProjectId:         sql.NullString{String: "project-1", Valid: true},
				PrimaryBusinessId: "business-1",
			}},
			RequirementsModel: &workItemWebhookRequirementsModel{spaceID: "space-requirement"},
		},
		SpaceIDQueryRepo: &workItemWebhookSpaceQuery{spaceID: "space-business"},
	}
	now := time.Unix(1800000303, 0).UTC()
	wi := &model.WorkItems{Id: "wi-conflict", WorkItemType: "bug", Title: "修复缺陷", Status: "pending", CreatedAt: now, UpdatedAt: now}

	err := publishWorkItemWebhookEvent(context.Background(), svcCtx, wi, workItemWebhookContext{
		EventType: "work_item.created",
		BugID:     "bug-conflict",
		ProjectID: "task-project",
		SpaceID:   "task-space",
	})
	if err != nil {
		t.Fatalf("publish bug work item webhook: %v", err)
	}
	if len(fake.events) != 1 || fake.events[0].ScopeType != "space" || fake.events[0].ScopeID != "space-requirement" {
		t.Fatalf("event scope = %#v, want canonical requirement space", fake.events)
	}
}

func TestWorkItemWebhookContextBugUsesParentBugOwnership(t *testing.T) {
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{
		BugWorkItemsModel: &workItemWebhookBugLinks{bugID: "bug-owner"},
		BugsModel: &workItemWebhookBugsModel{bug: &model.Bugs{
			Id:            "bug-owner",
			RequirementId: sql.NullString{String: "requirement-bug", Valid: true},
			ProjectId:     sql.NullString{String: "project-bug", Valid: true},
		}},
	}}
	ctx := NewWorkItemService(context.Background(), svcCtx).workItemWebhookContext("work_item.updated", &model.WorkItems{
		Id:                "work-item-bug",
		WorkItemType:      "bug",
		RequirementId:     "requirement-stale",
		RequirementNodeId: "node-stale",
	})

	if ctx.BugID != "bug-owner" || ctx.ProjectID != "project-bug" || ctx.RequirementID != "requirement-bug" || ctx.NodeID != "" {
		t.Fatalf("Bug WorkItem context = %#v, want parent Bug ownership", ctx)
	}
}

func TestPublishWorkItemWebhookEventRejectsCrossTypeBugContext(t *testing.T) {
	fake := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: fake}
	now := time.Unix(1800000304, 0).UTC()

	err := publishWorkItemWebhookEvent(context.Background(), svcCtx, &model.WorkItems{
		Id:           "wi-requirement",
		WorkItemType: "requirement",
		CreatedAt:    now,
		UpdatedAt:    now,
	}, workItemWebhookContext{BugID: "bug-1"})
	if err == nil {
		t.Fatal("requirement WorkItem with Bug context error = nil")
	}
	err = publishWorkItemWebhookEvent(context.Background(), svcCtx, &model.WorkItems{
		Id:           "wi-bug-without-parent",
		WorkItemType: "bug",
		CreatedAt:    now,
		UpdatedAt:    now,
	}, workItemWebhookContext{})
	if err == nil {
		t.Fatal("Bug WorkItem without Bug context error = nil")
	}
	if len(fake.events) != 0 {
		t.Fatalf("cross-type WorkItems emitted events: %#v", fake.events)
	}
}

func TestPublishLifecycleRequirementTaskDoesNotLookupBug(t *testing.T) {
	fake := &fakeWebhookRepo{}
	bugLookup := &lifecycleBugLookupGuard{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: fake,
		ModelStores: svc.ModelStores{BugWorkItemsModel: bugLookup},
	}

	err := publishLifecycleTaskWebhookEventWithScope(context.Background(), svcCtx, types.LifecycleTask{
		ID:            "task-requirement",
		WorkItemID:    "work-item-requirement",
		RequirementID: "requirement-1",
		Status:        "completed",
	}, "task.completed", "project", "project-1")
	if err != nil {
		t.Fatalf("publish lifecycle requirement task: %v", err)
	}
	if bugLookup.calls != 0 {
		t.Fatalf("Bug lookup calls = %d, want 0 for requirement lifecycle task", bugLookup.calls)
	}
	if len(fake.events) != 1 {
		t.Fatalf("events = %d, want 1", len(fake.events))
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(fake.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if envelope.Scope["requirementId"] != "requirement-1" {
		t.Fatalf("unexpected requirement task scope: %#v", envelope.Scope)
	}
	if _, ok := envelope.Scope["bugId"]; ok {
		t.Fatalf("requirement task must not contain bugId: %#v", envelope.Scope)
	}
}
