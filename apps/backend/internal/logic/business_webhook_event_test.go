package logic

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestBusinessLifecyclePublishesDomainWebhookSnapshots(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	businessRepo := &businessWebhookRepository{
		current: repo.BusinessRecord{
			ID: "business-1", SpaceID: "space-1", SpaceName: "Main Space", ParentID: "parent-1",
			Name: "Payments", Description: "Payment domain", Status: "ACTIVE", CreatedBy: "creator-1", UpdatedBy: "creator-1",
			CreatedAt: time.Unix(1776000000, 0).UTC(), UpdatedAt: time.Unix(1776000000, 0).UTC(),
		},
	}
	logic := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	}), &svc.ServiceContext{
		BusinessRepo:         businessRepo,
		WebhookRepo:          webhookRepo,
		KnowledgeMappingRepo: &fakeAPIKnowledgeMappingRepo{},
	})

	created, err := logic.CreateBusiness(&types.CreateLifecycleBusinessRequest{
		SpaceID: "space-1", ParentID: "parent-1", Name: "Payments", Description: "Payment domain", Status: "ACTIVE",
	})
	if err != nil || created == nil {
		t.Fatalf("CreateBusiness() = %#v, %v", created, err)
	}
	if created.WikiID != "" {
		t.Fatalf("unexpected Wiki ID without a Nexus client: %q", created.WikiID)
	}
	if _, err := logic.EnsureBusinessNexusWiki(created.ID); err == nil || err.Error() != "nexus not configured" {
		t.Fatalf("EnsureBusinessNexusWiki() error = %v, want nexus not configured", err)
	}
	name := "Payments Core"
	if _, err := logic.PatchBusiness("business-1", &types.PatchLifecycleBusinessRequest{Name: &name}); err != nil {
		t.Fatalf("PatchBusiness() error = %v", err)
	}
	if _, err := logic.DeleteBusiness("business-1"); err != nil {
		t.Fatalf("DeleteBusiness() error = %v", err)
	}

	waitForBusinessWebhookEvents(t, webhookRepo, 3)
	byType := make(map[string]repo.WebhookEventRecord)
	webhookRepo.mu.Lock()
	for _, event := range webhookRepo.events {
		byType[event.EventType] = event
	}
	webhookRepo.mu.Unlock()
	for _, eventType := range []string{"business.created", "business.updated", "business.deleted"} {
		event, ok := byType[eventType]
		if !ok {
			t.Fatalf("missing %s event: %#v", eventType, byType)
		}
		var envelope struct {
			EventType string         `json:"eventType"`
			Object    map[string]any `json:"object"`
			Payload   map[string]any `json:"payload"`
		}
		if err := json.Unmarshal(event.Payload, &envelope); err != nil {
			t.Fatalf("decode %s payload: %v", eventType, err)
		}
		if envelope.EventType != eventType || envelope.Object["type"] != "business" || envelope.Object["id"] != "business-1" {
			t.Fatalf("unexpected %s envelope: %#v", eventType, envelope)
		}
		if envelope.Payload["externalDomainId"] != "business-1" || envelope.Payload["externalWorkspaceId"] != "space-1" {
			t.Fatalf("unexpected %s identity payload: %#v", eventType, envelope.Payload)
		}
		if envelope.Payload["parentExternalId"] != "parent-1" {
			t.Fatalf("unexpected %s parent payload: %#v", eventType, envelope.Payload)
		}
	}
	if got := byType["business.deleted"].Payload; len(got) == 0 {
		t.Fatal("deleted event payload is empty")
	}
}

func TestLegacyParentBusinessWebhookUsesBusinessLineContract(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	business := types.ParentBusiness{
		ID:           17,
		BusinessID:   "legacy-business-1",
		BusinessName: "Legacy Payments",
		SpaceID:      "space-1",
		SpaceName:    "Main Space",
		CreatedBy:    "creator-1",
		UpdatedBy:    "editor-1",
		DateCreated:  1776000000,
		DateUpdated:  1776003600,
	}
	if err := publishParentBusinessWebhookEvent(context.Background(), &svc.ServiceContext{WebhookRepo: webhookRepo}, business, "business.created"); err != nil {
		t.Fatalf("publish legacy parent business webhook: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
		Scope   map[string]any `json:"scope"`
		Object  map[string]any `json:"object"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode legacy webhook: %v", err)
	}
	if envelope.Payload["businessId"] != "legacy-business-1" || envelope.Payload["businessLineId"] != "legacy-business-1" {
		t.Fatalf("missing legacy business line id: %#v", envelope.Payload)
	}
	if envelope.Scope["businessId"] != "legacy-business-1" || envelope.Payload["legacyParentBusinessId"] != float64(17) {
		t.Fatalf("missing legacy business scope: payload=%#v scope=%#v", envelope.Payload, envelope.Scope)
	}
	version, ok := envelope.Object["version"].(float64)
	if !ok || version < float64(time.Now().Add(-time.Second).UnixNano()) {
		t.Fatalf("legacy business version = %#v, want current millisecond-based version", envelope.Object["version"])
	}
}

func TestBusinessWebhookCarriesDomainWikiInSnapshotAndMetadata(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	business := types.LifecycleBusiness{
		ID:        "business-1",
		SpaceID:   "space-1",
		SpaceName: "Main Space",
		Name:      "Payments",
		Status:    "ACTIVE",
		WikiID:    "wiki-1",
		UpdatedAt: 1776000000,
	}
	if err := publishBusinessWebhookEvent(context.Background(), &svc.ServiceContext{WebhookRepo: webhookRepo}, business, "business.updated"); err != nil {
		t.Fatalf("publish business webhook: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
		Object  map[string]any `json:"object"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode business webhook: %v", err)
	}
	if envelope.Payload["wikiId"] != "wiki-1" || envelope.Payload["nexusWikiId"] != "wiki-1" {
		t.Fatalf("missing Domain Wiki payload: %#v", envelope.Payload)
	}
	if envelope.Payload["externalType"] != "domain" {
		t.Fatalf("business webhook externalType = %#v, want domain", envelope.Payload["externalType"])
	}
	version, ok := envelope.Object["version"].(float64)
	if !ok || version < float64(time.Now().Add(-time.Second).UnixNano()) {
		t.Fatalf("business webhook version = %#v, want current millisecond-based version", envelope.Object["version"])
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["wikiId"] != "wiki-1" {
		t.Fatalf("missing Domain Wiki metadata: %#v", envelope.Payload["metadata"])
	}
	snapshot, ok := envelope.Payload["snapshot"].(map[string]any)
	if !ok || snapshot["wikiId"] != "wiki-1" {
		t.Fatalf("missing Domain Wiki snapshot: %#v", envelope.Payload["snapshot"])
	}
}

func TestBusinessWikiBindingUsesBusinessUpdatedWithFreshDomainVersion(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	business := types.LifecycleBusiness{
		ID:        "business-1",
		SpaceID:   "space-1",
		Name:      "Payments",
		Status:    "ACTIVE",
		WikiID:    "wiki-1",
		UpdatedAt: 100,
	}
	if err := publishBusinessWebhookEventWithOptions(context.Background(), &svc.ServiceContext{WebhookRepo: webhookRepo}, business, "business.updated", "source"); err != nil {
		t.Fatalf("publish business Wiki binding webhook: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		EventType string         `json:"eventType"`
		Object    map[string]any `json:"object"`
		Payload   map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode business Wiki binding webhook: %v", err)
	}
	if envelope.EventType != "business.updated" {
		t.Fatalf("eventType = %q, want business.updated", envelope.EventType)
	}
	if envelope.Object["type"] != "business" {
		t.Fatalf("object type = %#v, want business", envelope.Object["type"])
	}
	version, ok := envelope.Object["version"].(float64)
	if !ok || version <= 100 {
		t.Fatalf("object version = %#v, want a fresh version", envelope.Object["version"])
	}
	if envelope.Payload["externalType"] != "domain" || envelope.Payload["domainWikiBindingAuthority"] != "source" {
		t.Fatalf("unexpected binding contract: %#v", envelope.Payload)
	}
}

func waitForBusinessWebhookEvents(t *testing.T, webhookRepo *fakeWebhookRepo, want int) {
	t.Helper()
	deadline := time.After(time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		webhookRepo.mu.Lock()
		got := len(webhookRepo.events)
		webhookRepo.mu.Unlock()
		if got >= want {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("expected at least %d business webhook events, got %d", want, got)
		case <-ticker.C:
		}
	}
}

type businessWebhookRepository struct {
	current repo.BusinessRecord
}

func (r *businessWebhookRepository) List(context.Context, repo.BusinessListFilter) ([]repo.BusinessRecord, int64, error) {
	return nil, 0, nil
}

func (r *businessWebhookRepository) Create(_ context.Context, input repo.CreateBusinessInput) (repo.BusinessRecord, error) {
	row := r.current
	row.Name = input.Name
	row.Description = input.Description
	row.Status = input.Status
	row.SpaceID = input.SpaceID
	row.ParentID = input.ParentID
	return row, nil
}

func (r *businessWebhookRepository) Get(context.Context, string) (repo.BusinessRecord, error) {
	return r.current, nil
}

func (r *businessWebhookRepository) Update(_ context.Context, input repo.UpdateBusinessInput) (repo.BusinessRecord, error) {
	r.current.Name = input.Name
	r.current.Description = input.Description
	r.current.Status = input.Status
	r.current.SpaceID = input.SpaceID
	r.current.UpdatedBy = input.UpdatedBy
	r.current.UpdatedAt = time.Now().UTC()
	return r.current, nil
}

func (r *businessWebhookRepository) Delete(context.Context, string, string) error { return nil }

func (r *businessWebhookRepository) ListChildrenByParentIDs(context.Context, []string, string) ([]repo.BusinessRecord, error) {
	return nil, nil
}

func (r *businessWebhookRepository) CountActiveChildren(context.Context, string) (int64, error) {
	return 0, nil
}
