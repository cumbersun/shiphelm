package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestEnsureNexusIntegrationForSpaceCreatesProviderSubscription(t *testing.T) {
	enabled := true

	webhookRepo := &fakeWebhookRepo{}
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "https://nexus.example",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_test",
				Authorization: "Bearer token_test",
			},
		}}},
		WebhookRepo: webhookRepo,
	})

	err := logic.ensureNexusIntegrationForSpace(repo.SpaceRecord{ID: "space-1", Name: "支付空间"})
	if err != nil {
		t.Fatalf("ensureNexusIntegrationForSpace: %v", err)
	}
	if len(webhookRepo.synced) != 1 {
		t.Fatalf("expected one synced subscription, got %d", len(webhookRepo.synced))
	}
	sub := webhookRepo.synced[0]
	if sub.ScopeType != "space" || sub.ScopeID != "space-1" || !strings.HasSuffix(sub.URL, "/webhook/integration/providers/Codrive") {
		t.Fatalf("unexpected subscription: %#v", sub)
	}
	var headers map[string]string
	if err := json.Unmarshal(sub.Headers, &headers); err != nil {
		t.Fatalf("decode subscription headers: %v", err)
	}
	if headers["Authorization"] != "Bearer token_test" {
		t.Fatalf("delivery headers must contain Nexus API Authorization")
	}
	if headers["x-api-key"] != "ak_test" {
		t.Fatalf("delivery headers must contain Nexus API key")
	}
	if webhookRepo.recoverOrphanedCall != 1 {
		t.Fatalf("expected orphaned dispatched events recovery after sync, got %d", webhookRepo.recoverOrphanedCall)
	}
}

func TestEnsureNexusIntegrationForSpaceSkipsIncompleteConfig(t *testing.T) {
	enabled := true

	webhookRepo := &fakeWebhookRepo{}
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
		}}},
		WebhookRepo: webhookRepo,
	})

	err := logic.ensureNexusIntegrationForSpace(repo.SpaceRecord{ID: "space-1", Name: "支付空间"})
	if err != nil {
		t.Fatalf("ensureNexusIntegrationForSpace should not fail when nexus webhook config is incomplete: %v", err)
	}
	if len(webhookRepo.synced) != 0 {
		t.Fatalf("expected no synced subscriptions for incomplete config, got %d", len(webhookRepo.synced))
	}
	if webhookRepo.recoverOrphanedCall != 0 {
		t.Fatalf("expected no recovery when subscription sync is skipped, got %d", webhookRepo.recoverOrphanedCall)
	}
}

func TestEnsureNexusIntegrationForProjectSkipsProjectWithoutSpace(t *testing.T) {
	enabled := true

	webhookRepo := &fakeWebhookRepo{}
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "https://nexus.example",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_test",
				Authorization: "Bearer token_test",
			},
		}}},
		WebhookRepo: webhookRepo,
	})

	if err := logic.ensureNexusIntegrationForProject(lifecycleRequirementProjectContext{ProjectID: "project-1"}); err != nil {
		t.Fatalf("ensureNexusIntegrationForProject should skip empty space: %v", err)
	}
	if len(webhookRepo.synced) != 0 {
		t.Fatalf("expected no synced subscriptions without a space id, got %d", len(webhookRepo.synced))
	}
}
