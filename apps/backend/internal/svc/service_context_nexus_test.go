package svc

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
)

type fakeSvcSpaceRepo struct {
	spaces []repo.SpaceRecord
}

func (f *fakeSvcSpaceRepo) List(context.Context, repo.SpaceListFilter) ([]repo.SpaceRecord, int64, error) {
	return f.spaces, int64(len(f.spaces)), nil
}

func (f *fakeSvcSpaceRepo) Create(context.Context, repo.CreateSpaceInput) (repo.SpaceRecord, error) {
	return repo.SpaceRecord{}, errors.New("not implemented")
}

func (f *fakeSvcSpaceRepo) Get(context.Context, string) (repo.SpaceRecord, error) {
	return repo.SpaceRecord{}, errors.New("not implemented")
}

func (f *fakeSvcSpaceRepo) ListBusinesses(context.Context, string) ([]repo.SpaceBusinessRecord, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeSvcSpaceRepo) Update(context.Context, repo.UpdateSpaceInput) (repo.SpaceRecord, error) {
	return repo.SpaceRecord{}, errors.New("not implemented")
}

func (f *fakeSvcSpaceRepo) Delete(context.Context, string, string) error {
	return errors.New("not implemented")
}

type fakeSvcWebhookRepo struct {
	disableConfiguredCalls int
	synced                 []repo.WebhookSubscriptionRecord
	recoverCalls           int
}

func (f *fakeSvcWebhookRepo) ListSubscriptions(context.Context, repo.WebhookSubscriptionFilter) ([]repo.WebhookSubscriptionRecord, int64, error) {
	return nil, 0, nil
}

func (f *fakeSvcWebhookRepo) FindSubscription(context.Context, string) (repo.WebhookSubscriptionRecord, error) {
	return repo.WebhookSubscriptionRecord{}, nil
}

func (f *fakeSvcWebhookRepo) CreateSubscription(_ context.Context, rec repo.WebhookSubscriptionRecord) (repo.WebhookSubscriptionRecord, error) {
	return rec, nil
}

// 个人推送相关的接口方法：这个 fake 只为 svc 装配测试服务，一律空实现。
func (f *fakeSvcWebhookRepo) CreateUserSubscription(_ context.Context, rec repo.WebhookSubscriptionRecord, _ int) (repo.WebhookSubscriptionRecord, error) {
	return rec, nil
}

func (f *fakeSvcWebhookRepo) DeleteUserSubscription(context.Context, string) error { return nil }

func (f *fakeSvcWebhookRepo) CountUserSubscriptions(context.Context, string) (int64, error) {
	return 0, nil
}

func (f *fakeSvcWebhookRepo) ReadUserFanoutOffset(context.Context) (int64, error) { return 0, nil }

func (f *fakeSvcWebhookRepo) FindPreviousObjectSnapshot(context.Context, string, string, int64) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (f *fakeSvcWebhookRepo) RecordUserFanoutRun(context.Context, string, error) {}

func (f *fakeSvcWebhookRepo) ListOutboxAfter(context.Context, int64, int) ([]repo.NexusOutboxRow, error) {
	return nil, nil
}

func (f *fakeSvcWebhookRepo) ListEnabledUserSubscriptions(context.Context) ([]repo.WebhookSubscriptionRecord, error) {
	return nil, nil
}

func (f *fakeSvcWebhookRepo) CommitUserFanout(context.Context, int64, repo.WebhookFanoutPlan) (int, error) {
	return 0, nil
}

func (f *fakeSvcWebhookRepo) AdvanceUserFanoutOffset(context.Context, int64, int64) error { return nil }

func (f *fakeSvcWebhookRepo) ResumeUserSubscription(_ context.Context, _ string) (repo.WebhookSubscriptionRecord, error) {
	return repo.WebhookSubscriptionRecord{}, nil
}

func (f *fakeSvcWebhookRepo) UpdateSubscription(_ context.Context, rec repo.WebhookSubscriptionRecord) (repo.WebhookSubscriptionRecord, error) {
	return rec, nil
}

func (f *fakeSvcWebhookRepo) DeleteSubscription(context.Context, string) error { return nil }

func (f *fakeSvcWebhookRepo) SyncConfiguredSubscriptions(_ context.Context, records []repo.WebhookSubscriptionRecord) error {
	f.synced = append([]repo.WebhookSubscriptionRecord(nil), records...)
	return nil
}

func (f *fakeSvcWebhookRepo) DisableConfiguredNexusSubscriptions(context.Context) (int64, error) {
	f.disableConfiguredCalls++
	return 16, nil
}

func (f *fakeSvcWebhookRepo) ListAllSubscriptions(context.Context, repo.WebhookSubscriptionFilter) ([]repo.WebhookSubscriptionRecord, error) {
	return nil, nil
}

func (f *fakeSvcWebhookRepo) ListDeliveries(context.Context, repo.WebhookDeliveryFilter) ([]repo.WebhookDeliveryRecord, int64, error) {
	return nil, 0, nil
}

func (f *fakeSvcWebhookRepo) ListAllDeliveries(context.Context, repo.WebhookDeliveryFilter) ([]repo.WebhookDeliveryRecord, error) {
	return nil, nil
}

func (f *fakeSvcWebhookRepo) FindDelivery(context.Context, string) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeSvcWebhookRepo) CreateDeliveryWithAttempt(context.Context, repo.CreateWebhookDeliveryInput) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeSvcWebhookRepo) ReplayDelivery(context.Context, string) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeSvcWebhookRepo) CreateEvent(_ context.Context, rec repo.WebhookEventRecord) (repo.WebhookEventRecord, error) {
	return rec, nil
}

func (f *fakeSvcWebhookRepo) DispatchPendingEvents(context.Context, int) (int, error) {
	return 0, nil
}

func (f *fakeSvcWebhookRepo) RecoverOrphanedDispatchedEvents(context.Context, int) (int, error) {
	f.recoverCalls++
	return 0, nil
}

func (f *fakeSvcWebhookRepo) ClaimDueDeliveries(context.Context, int, int, int) ([]repo.WebhookDeliveryRecord, error) {
	return nil, nil
}

func (f *fakeSvcWebhookRepo) RecoverStaleSendingDeliveries(context.Context, time.Duration, int) (int, error) {
	return 0, nil
}

func (f *fakeSvcWebhookRepo) FindEventByEventID(context.Context, string) (repo.WebhookEventRecord, error) {
	return repo.WebhookEventRecord{}, nil
}

func (f *fakeSvcWebhookRepo) FindEventsByEventIDs(context.Context, []string) (map[string]repo.WebhookEventRecord, error) {
	return map[string]repo.WebhookEventRecord{}, nil
}

func (f *fakeSvcWebhookRepo) ListDeliveryAttempts(context.Context, string) ([]repo.WebhookDeliveryAttemptRecord, error) {
	return nil, nil
}

func (f *fakeSvcWebhookRepo) CompleteDeliveryAttempt(context.Context, repo.CompleteWebhookDeliveryAttemptInput) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeSvcWebhookRepo) GetMetrics(context.Context) (repo.WebhookMetricsRecord, error) {
	return repo.WebhookMetricsRecord{}, nil
}

func (f *fakeSvcWebhookRepo) CleanupRetention(context.Context, int, int, int) (repo.WebhookRetentionCleanupRecord, error) {
	return repo.WebhookRetentionCleanupRecord{}, nil
}

func TestSyncConfiguredWebhookSubscriptionsSkipsIncompleteNexusConfigWithoutDisablingExistingSubscriptions(t *testing.T) {
	enabled := true
	webhookRepo := &fakeSvcWebhookRepo{}
	svcCtx := &ServiceContext{
		Config: config.Config{
			Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
				Enabled: &enabled,
				URL:     "http://127.0.0.1:3000",
				Auth:    config.NexusWebhookAuthConf{APIKey: "ak_test"},
			}},
		},
		WebhookRepo: webhookRepo,
	}

	if err := syncConfiguredWebhookSubscriptions(context.Background(), svcCtx); err != nil {
		t.Fatalf("syncConfiguredWebhookSubscriptions: %v", err)
	}
	if webhookRepo.disableConfiguredCalls != 0 {
		t.Fatalf("incomplete local nexus config must not disable shared subscriptions, calls=%d", webhookRepo.disableConfiguredCalls)
	}
	if len(webhookRepo.synced) != 0 {
		t.Fatalf("incomplete nexus config must not sync subscriptions, got %d", len(webhookRepo.synced))
	}
	if webhookRepo.recoverCalls != 0 {
		t.Fatalf("incomplete nexus config must not recover orphaned events, calls=%d", webhookRepo.recoverCalls)
	}
}

func TestSyncConfiguredWebhookSubscriptionsSyncsCompleteNexusConfig(t *testing.T) {
	enabled := true
	webhookRepo := &fakeSvcWebhookRepo{}
	svcCtx := &ServiceContext{
		Config: config.Config{
			Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
				Enabled: &enabled,
				URL:     "http://127.0.0.1:3000",
				Auth: config.NexusWebhookAuthConf{
					APIKey:        "ak_test",
					Authorization: "Bearer token_test",
				},
			}},
		},
		SpaceRepo:   &fakeSvcSpaceRepo{spaces: []repo.SpaceRecord{{ID: "space-1"}}},
		WebhookRepo: webhookRepo,
	}

	if err := syncConfiguredWebhookSubscriptions(context.Background(), svcCtx); err != nil {
		t.Fatalf("syncConfiguredWebhookSubscriptions: %v", err)
	}
	if webhookRepo.disableConfiguredCalls != 0 {
		t.Fatalf("complete nexus config must not disable subscriptions, calls=%d", webhookRepo.disableConfiguredCalls)
	}
	if len(webhookRepo.synced) != 1 {
		t.Fatalf("expected one synced subscription, got %d", len(webhookRepo.synced))
	}
	if webhookRepo.recoverCalls != 1 {
		t.Fatalf("complete nexus config should recover orphaned events once, calls=%d", webhookRepo.recoverCalls)
	}
}

func TestResolveNexusClientConfigDoesNotUseWebhookNexus(t *testing.T) {
	cfg, ok := resolveNexusClientConfig(config.Config{
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			URL: "http://nexus.local",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_test",
				Authorization: "Bearer token_test",
			},
			TimeoutSeconds: 42,
		}},
	})
	if ok {
		t.Fatalf("context nexus client must not use Webhook.Nexus config: %#v", cfg)
	}
}

func TestResolveNexusClientConfigUsesOpenAPIShape(t *testing.T) {
	enabled := true
	cfg, ok := resolveNexusClientConfig(config.Config{
		Nexus: config.NexusConf{
			Enabled: &enabled,
			URL:     "http://openapi.nexus.local",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_openapi",
				Authorization: "Bearer token_openapi",
			},
			TimeoutSeconds: 60,
		},
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			URL: "http://webhook.nexus.local",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_webhook",
				Authorization: "Bearer token_webhook",
			},
		}},
	})
	if !ok {
		t.Fatalf("expected top-level nexus config")
	}
	if cfg.BaseURL != "http://openapi.nexus.local" || cfg.APIKey != "ak_openapi" || cfg.APIToken != "token_openapi" || cfg.TimeoutSeconds != 60 {
		t.Fatalf("unexpected top-level nexus config: %#v", cfg)
	}
}

func TestResolveNexusClientConfigUsesConfiguredAPIPrefix(t *testing.T) {
	enabled := true
	cfg, ok := resolveNexusClientConfig(config.Config{
		Nexus: config.NexusConf{
			Enabled:   &enabled,
			URL:       "http://127.0.0.1:3000",
			APIPrefix: "/v1",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_local",
				Authorization: "Bearer token_local",
			},
		},
	})
	if !ok {
		t.Fatalf("expected top-level nexus config")
	}
	if cfg.APIPrefix != "/v1" || cfg.WorkspaceID != "" {
		t.Fatalf("unexpected nexus config: %#v", cfg)
	}
}

func TestResolveNexusClientConfigDoesNotInferLocalAPIPrefix(t *testing.T) {
	enabled := true
	cfg, ok := resolveNexusClientConfig(config.Config{
		Nexus: config.NexusConf{
			Enabled: &enabled,
			URL:     "http://127.0.0.1:3000",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_local",
				Authorization: "Bearer token_local",
			},
		},
	})
	if !ok {
		t.Fatalf("expected top-level nexus config")
	}
	if cfg.APIPrefix != "" {
		t.Fatalf("expected empty api prefix without explicit config, got %#v", cfg)
	}
}

func TestConfiguredNexusWebhookSubscriptionIDIsUUID(t *testing.T) {
	got := configuredNexusWebhookSubscriptionID("space-1")
	if _, err := uuid.Parse(got); err != nil {
		t.Fatalf("subscription id must be uuid, got %q: %v", got, err)
	}
	if got != configuredNexusWebhookSubscriptionID(" space-1 ") {
		t.Fatalf("subscription id should be deterministic and trim space")
	}
}

func TestNexusProviderWebhookURLUsesProviderEndpoint(t *testing.T) {
	got, err := NexusProviderWebhookURL("http://127.0.0.1:3000", "Codrive")
	if err != nil {
		t.Fatalf("NexusProviderWebhookURL: %v", err)
	}
	if got != "http://127.0.0.1:3000/webhook/integration/providers/Codrive" {
		t.Fatalf("unexpected webhook url: %s", got)
	}
}

func TestConfiguredNexusWebhookSubscriptionUsesProviderEndpoint(t *testing.T) {
	enabled := true
	rec, err := ConfiguredNexusWebhookSubscriptionForSpace(config.Config{
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "http://127.0.0.1:3000",
		}},
	}, repo.SpaceRecord{ID: "space-1"})
	if err != nil {
		t.Fatalf("ConfiguredNexusWebhookSubscriptionForSpace: %v", err)
	}
	if rec.URL != "http://127.0.0.1:3000/webhook/integration/providers/Codrive" {
		t.Fatalf("unexpected webhook url: %s", rec.URL)
	}
}

func TestNexusWebhookSubscriptionReadyRequiresCompleteConfig(t *testing.T) {
	enabled := true
	ready, reason := NexusWebhookSubscriptionReady(config.Config{
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "http://127.0.0.1:3000",
			Auth:    config.NexusWebhookAuthConf{APIKey: "ak_test"},
		}},
	})
	if ready || reason == "" {
		t.Fatalf("expected incomplete nexus webhook config to be skipped, ready=%v reason=%q", ready, reason)
	}
}

func TestNexusWebhookSubscriptionReadyAcceptsCompleteConfig(t *testing.T) {
	enabled := true
	ready, reason := NexusWebhookSubscriptionReady(config.Config{
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "http://127.0.0.1:3000",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_test",
				Authorization: "Bearer token_test",
			},
		}},
	})
	if !ready || reason != "" {
		t.Fatalf("expected complete nexus webhook config to be ready, ready=%v reason=%q", ready, reason)
	}
}

func TestNexusWebhookSubscriptionReadyIgnoresTopLevelNexusConfig(t *testing.T) {
	enabled := true
	ready, reason := NexusWebhookSubscriptionReady(config.Config{
		Nexus: config.NexusConf{
			Enabled: &enabled,
			URL:     "http://127.0.0.1:3000",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_context",
				Authorization: "Bearer token_context",
			},
		},
	})
	if ready || reason == "" {
		t.Fatalf("webhook subscriptions must not use top-level Nexus config, ready=%v reason=%q", ready, reason)
	}
}

func TestConfiguredNexusWebhookSubscriptionDropsWorkspaceAndConnectionTemplateFields(t *testing.T) {
	enabled := true
	rec, err := ConfiguredNexusWebhookSubscriptionForSpace(config.Config{
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled:         &enabled,
			URL:             "http://127.0.0.1:3000",
			ExternalBaseURL: "https://codrive.example/",
			ExtraPayloadTemplate: map[string]any{
				"connectionId": "conn-legacy",
				"workspaceId":  "workspace-legacy",
				"source":       "codrive-local",
			},
		}},
	}, repo.SpaceRecord{ID: "space-1"})
	if err != nil {
		t.Fatalf("ConfiguredNexusWebhookSubscriptionForSpace: %v", err)
	}
	var template map[string]any
	if err := json.Unmarshal(rec.PayloadTemplate, &template); err != nil {
		t.Fatalf("decode payload template: %v", err)
	}
	if template["connectionId"] != nil || template["workspaceId"] != nil {
		t.Fatalf("legacy template fields leaked: %#v", template)
	}
	if template["source"] != "codrive-local" {
		t.Fatalf("expected non-legacy extra template field to remain: %#v", template)
	}
	if template["externalBaseUrl"] != "https://codrive.example" || template["artifactBaseUrl"] != "https://codrive.example" || template["codriveBaseUrl"] != "https://codrive.example" {
		t.Fatalf("expected external base url aliases to be propagated: %#v", template)
	}
}

func TestConfiguredNexusWebhookSubscriptionExcludesArtifactImports(t *testing.T) {
	enabled := true
	rec, err := ConfiguredNexusWebhookSubscriptionForSpace(config.Config{
		Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "http://127.0.0.1:3000",
			Events:  []string{"artifact.created"},
		}},
	}, repo.SpaceRecord{ID: "space-1"})
	if err != nil {
		t.Fatalf("ConfiguredNexusWebhookSubscriptionForSpace: %v", err)
	}
	var events []string
	if err := json.Unmarshal(rec.Events, &events); err != nil {
		t.Fatalf("decode canonical nexus event allowlist: %v", err)
	}
	seen := map[string]bool{}
	for _, event := range events {
		seen[event] = true
	}
	for _, event := range []string{
		"space.created",
		"space.updated",
		"space.deleted",
		"business.created",
		"business.updated",
		"business.deleted",
		"project.created",
		"project.updated",
		"project.members_changed",
		"project.deleted",
		"requirement.created",
		"requirement.updated",
		"requirement.status_changed",
		"requirement.type_changed",
		"requirement.relation_changed",
		"requirement.comment_changed",
		"requirement.material_link_changed",
		"requirement.deleted",
		"bug.created",
		"bug.updated",
		"bug.status_changed",
		"bug.comment_changed",
		"bug.deleted",
		"node.created",
		"node.updated",
		"node.status_changed",
		"node.deleted",
		"task.created",
		"task.status_changed",
		"task.completed",
		"work_item.created",
		"work_item.updated",
		"work_item.status_changed",
		"work_item.deleted",
	} {
		if !seen[event] {
			t.Fatalf("default nexus webhook events missing %s: %#v", event, events)
		}
	}
	for _, event := range []string{"artifact.created", "artifact.updated", "artifact.deleted"} {
		if seen[event] {
			t.Fatalf("Nexus preset must not deliver %s: %#v", event, events)
		}
	}
	if len(events) != 34 {
		t.Fatalf("Nexus allowlist has %d events, want 34: %#v", len(events), events)
	}
}
