package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type fakeWebhookBusinessLinkRepo struct {
	requirementIDs map[string][]string
}

func (f *fakeWebhookBusinessLinkRepo) ReplaceRequirementBusinesses(context.Context, string, []string) error {
	return nil
}

func (f *fakeWebhookBusinessLinkRepo) GetRequirementBusinessIDs(_ context.Context, requirementID string) ([]string, error) {
	return append([]string(nil), f.requirementIDs[requirementID]...), nil
}

func (f *fakeWebhookBusinessLinkRepo) BatchGetRequirementBusinessIDs(_ context.Context, requirementIDs []string) (map[string][]string, error) {
	result := make(map[string][]string, len(requirementIDs))
	for _, requirementID := range requirementIDs {
		result[requirementID] = append([]string(nil), f.requirementIDs[requirementID]...)
	}
	return result, nil
}

func (f *fakeWebhookBusinessLinkRepo) ReplaceProjectBusinesses(context.Context, string, []string) error {
	return nil
}

func (f *fakeWebhookBusinessLinkRepo) GetProjectBusinessIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}

func (f *fakeWebhookBusinessLinkRepo) BatchGetProjectBusinessIDs(_ context.Context, projectIDs []string) (map[string][]string, error) {
	result := make(map[string][]string, len(projectIDs))
	for _, projectID := range projectIDs {
		result[projectID] = []string{}
	}
	return result, nil
}

var _ repo.BusinessLinkRepository = (*fakeWebhookBusinessLinkRepo)(nil)

func TestRequirementChildWebhookEventsOmitInheritedBusinessLineIDs(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		BusinessLinkRepo: &fakeWebhookBusinessLinkRepo{requirementIDs: map[string][]string{
			"req-1": {"biz-1", "biz-2"},
		}},
	}
	requirement := &model.Requirements{
		Id:         "req-1",
		ProjectId:  sql.NullString{String: "project-1", Valid: true},
		BusinessId: sql.NullString{String: "biz-primary", Valid: true},
		UpdatedAt:  time.Date(2026, 7, 5, 10, 0, 0, 0, time.UTC),
	}
	node := &model.RequirementNodes{Id: "node-1", RequirementId: "req-1", UpdatedAt: requirement.UpdatedAt}

	if err := publishRequirementNodeWebhookEvent(context.Background(), svcCtx, requirement, node, "node.updated"); err != nil {
		t.Fatalf("publish requirement node webhook: %v", err)
	}
	if err := publishRequirementCommentWebhookEvent(context.Background(), svcCtx, requirement, node, "comment-1", "user-1", "comment", "created", requirement.UpdatedAt); err != nil {
		t.Fatalf("publish requirement comment webhook: %v", err)
	}
	workItem := &model.WorkItems{
		Id:                "wi-1",
		RequirementId:     "req-1",
		RequirementNodeId: "node-1",
		WorkItemType:      "requirement",
		UpdatedAt:         requirement.UpdatedAt,
		CreatedAt:         requirement.UpdatedAt,
	}
	if err := publishWorkItemWebhookEvent(context.Background(), svcCtx, workItem, workItemWebhookContext{
		EventType:     "work_item.updated",
		ProjectID:     "project-1",
		RequirementID: "req-1",
	}); err != nil {
		t.Fatalf("publish requirement work item webhook: %v", err)
	}

	if len(webhookRepo.events) != 3 {
		t.Fatalf("expected three webhook events, got %d", len(webhookRepo.events))
	}
	for _, event := range webhookRepo.events {
		var envelope struct {
			Scope   map[string]any `json:"scope"`
			Payload map[string]any `json:"payload"`
		}
		if err := json.Unmarshal(event.Payload, &envelope); err != nil {
			t.Fatalf("decode %s webhook: %v", event.EventType, err)
		}
		for _, field := range []string{"businessId", "businessLineId", "businessIds"} {
			if _, ok := envelope.Payload[field]; ok {
				t.Fatalf("%s unexpectedly copied requirement business field %q into payload: %#v", event.EventType, field, envelope.Payload)
			}
			if _, ok := envelope.Scope[field]; ok {
				t.Fatalf("%s unexpectedly copied requirement business field %q into scope: %#v", event.EventType, field, envelope.Scope)
			}
		}
	}
}

func TestDeletedBugWebhookPreservesBusinessLineSnapshot(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{
			ProjectsModel: &bugSpaceProjectsModel{spaceID: "space-1"},
		},
	}
	bug := &model.Bugs{
		Id:                "bug-1",
		ProjectId:         sql.NullString{String: "project-1", Valid: true},
		PrimaryBusinessId: "biz-primary",
		UpdatedAt:         time.Date(2026, 7, 5, 11, 0, 0, 0, time.UTC),
		CreatedAt:         time.Date(2026, 7, 5, 10, 0, 0, 0, time.UTC),
	}
	if err := publishBugWebhookEventWithBusinessIDs(context.Background(), svcCtx, bug, "bug.deleted", []string{"biz-collaboration"}); err != nil {
		t.Fatalf("publish deleted bug webhook: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode webhook: %v", err)
	}
	if envelope.Payload["businessId"] != "biz-primary" || envelope.Payload["primaryBusinessId"] != "biz-primary" {
		t.Fatalf("missing primary business line: %#v", envelope.Payload)
	}
	businessIDs, ok := envelope.Payload["businessIds"].([]any)
	if !ok || len(businessIDs) != 2 || businessIDs[0] != "biz-primary" || businessIDs[1] != "biz-collaboration" {
		t.Fatalf("deleted bug lost business line snapshot: %#v", envelope.Payload["businessIds"])
	}
}

func TestStandaloneBugWebhookDoesNotUseCollaborationBusinessForSpace(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	spaceQuery := &bugSpaceQueryRepo{spaceID: "space-collaboration"}
	svcCtx := &svc.ServiceContext{
		WebhookRepo:      webhookRepo,
		SpaceIDQueryRepo: spaceQuery,
	}
	bug := &model.Bugs{
		Id:        "bug-without-primary",
		Title:     "standalone bug",
		Status:    "new",
		UpdatedAt: time.Date(2026, 7, 5, 11, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2026, 7, 5, 10, 0, 0, 0, time.UTC),
	}

	err := publishBugWebhookEventWithBusinessIDs(context.Background(), svcCtx, bug, "bug.created", []string{"biz-collaboration"})
	if err == nil {
		t.Fatal("publish standalone Bug without primary_business_id error = nil")
	}
	if spaceQuery.calls != 0 {
		t.Fatalf("collaboration business was used for Space lookup: calls=%d", spaceQuery.calls)
	}
	if len(webhookRepo.events) != 0 {
		t.Fatalf("events = %d, want 0 for an unresolved canonical Space", len(webhookRepo.events))
	}
}

func TestRequirementWebhookIncludesBusinessLineAliases(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo}
	requirement := types.LifecycleRequirement{
		ID:             "req-1",
		ProjectID:      "project-1",
		BusinessID:     "biz-primary",
		LeadBusinessID: "biz-lead",
		BusinessIDs:    []string{"biz-primary", "biz-collaboration"},
		UpdatedAt:      100,
	}
	if err := publishRequirementWebhookEvent(context.Background(), svcCtx, requirement, "requirement.updated"); err != nil {
		t.Fatalf("publish requirement webhook: %v", err)
	}
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode webhook: %v", err)
	}
	if envelope.Payload["businessId"] != "biz-primary" || envelope.Payload["businessLineId"] != "biz-primary" {
		t.Fatalf("missing requirement business line aliases: %#v", envelope.Payload)
	}
	if envelope.Payload["leadBusinessId"] != "biz-lead" || envelope.Scope["leadBusinessId"] != "biz-lead" {
		t.Fatalf("missing requirement lead business: payload=%#v scope=%#v", envelope.Payload, envelope.Scope)
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["codriveBusinessId"] != "biz-primary" || metadata["leadBusinessId"] != "biz-lead" || envelope.Scope["businessId"] != "biz-primary" {
		t.Fatalf("missing requirement business line metadata/scope: metadata=%#v scope=%#v", metadata, envelope.Scope)
	}
}
