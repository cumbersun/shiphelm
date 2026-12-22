package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	webhookpkg "gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

type fakeWebhookRepo struct {
	fanoutOffset         int64
	fanoutItems          []repo.WebhookFanoutItem
	outboxRows           []repo.NexusOutboxRow
	fanoutOffsetMovedErr error
	created              repo.WebhookSubscriptionRecord
	synced               []repo.WebhookSubscriptionRecord
	events               []repo.WebhookEventRecord
	eventsByID           map[string]repo.WebhookEventRecord
	subscriptions        map[string]repo.WebhookSubscriptionRecord
	dueDeliveries        []repo.WebhookDeliveryRecord
	completedAttempts    []repo.CompleteWebhookDeliveryAttemptInput
	createEventErr       error
	createEventCalls     int
	syncConfiguredErr    error
	disabledNexus        int64
	recoverOrphanedCall  int
	mu                   sync.Mutex
}

func (f *fakeWebhookRepo) ListSubscriptions(context.Context, repo.WebhookSubscriptionFilter) ([]repo.WebhookSubscriptionRecord, int64, error) {
	return nil, 0, nil
}

func (f *fakeWebhookRepo) ListAllSubscriptions(context.Context, repo.WebhookSubscriptionFilter) ([]repo.WebhookSubscriptionRecord, error) {
	return nil, nil
}

func (f *fakeWebhookRepo) FindSubscription(_ context.Context, id string) (repo.WebhookSubscriptionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subscriptions != nil {
		return f.subscriptions[id], nil
	}
	return repo.WebhookSubscriptionRecord{}, nil
}

func (f *fakeWebhookRepo) CreateSubscription(_ context.Context, rec repo.WebhookSubscriptionRecord) (repo.WebhookSubscriptionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = rec
	return rec, nil
}

func (f *fakeWebhookRepo) UpdateSubscription(_ context.Context, rec repo.WebhookSubscriptionRecord) (repo.WebhookSubscriptionRecord, error) {
	return rec, nil
}

func (f *fakeWebhookRepo) DeleteSubscription(context.Context, string) error { return nil }

// 个人推送三法：fake 里实现真实的上限语义，这样 logic 层单测能真验到"第 4 条被拒"，
// 而不是靠一个永远返回 nil 的桩给出假绿。
func (f *fakeWebhookRepo) CreateUserSubscription(_ context.Context, rec repo.WebhookSubscriptionRecord, maxPerUser int) (repo.WebhookSubscriptionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(rec.ScopeType) != repo.WebhookScopeTypeUser || strings.TrimSpace(rec.ScopeID) == "" {
		return repo.WebhookSubscriptionRecord{}, repo.ErrWebhookNotUserScope
	}
	count := 0
	for _, existing := range f.subscriptions {
		if existing.ScopeType == repo.WebhookScopeTypeUser && existing.ScopeID == rec.ScopeID {
			count++
		}
	}
	if maxPerUser > 0 && count >= maxPerUser {
		return repo.WebhookSubscriptionRecord{}, repo.ErrWebhookUserSubscriptionLimit
	}
	if strings.TrimSpace(rec.ID) == "" {
		rec.ID = fmt.Sprintf("user-sub-%d", count+1)
	}
	if f.subscriptions == nil {
		f.subscriptions = map[string]repo.WebhookSubscriptionRecord{}
	}
	f.subscriptions[rec.ID] = rec
	f.created = rec
	return rec, nil
}

func (f *fakeWebhookRepo) DeleteUserSubscription(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.subscriptions[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	if rec.ScopeType != repo.WebhookScopeTypeUser {
		return repo.ErrWebhookNotUserScope
	}
	delete(f.subscriptions, id)
	return nil
}

// 扇出五法：fake 里给出可用的内存实现，让扇出逻辑的单测真跑得起来。
func (f *fakeWebhookRepo) ReadUserFanoutOffset(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fanoutOffset, nil
}

func (f *fakeWebhookRepo) ListOutboxAfter(_ context.Context, afterID int64, limit int) ([]repo.NexusOutboxRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]repo.NexusOutboxRow, 0, limit)
	for _, row := range f.outboxRows {
		if row.ID > afterID {
			out = append(out, row)
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (f *fakeWebhookRepo) ListEnabledUserSubscriptions(context.Context) ([]repo.WebhookSubscriptionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []repo.WebhookSubscriptionRecord
	for _, sub := range f.subscriptions {
		if sub.ScopeType == repo.WebhookScopeTypeUser && sub.Enabled && !sub.PausedBySystem {
			out = append(out, sub)
		}
	}
	return out, nil
}

func (f *fakeWebhookRepo) CommitUserFanout(_ context.Context, expectedOffset int64, plan repo.WebhookFanoutPlan) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fanoutOffset != expectedOffset {
		return 0, f.fanoutOffsetMovedErr
	}
	f.fanoutItems = append(f.fanoutItems, plan.Items...)
	f.fanoutOffset = plan.LastOffsetID
	return len(plan.Items), nil
}

func (f *fakeWebhookRepo) AdvanceUserFanoutOffset(_ context.Context, expectedOffset, newOffset int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fanoutOffset == expectedOffset {
		f.fanoutOffset = newOffset
	}
	return nil
}

func (f *fakeWebhookRepo) RecordUserFanoutRun(context.Context, string, error) {}

func (f *fakeWebhookRepo) ResumeUserSubscription(_ context.Context, id string) (repo.WebhookSubscriptionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.subscriptions[id]
	if !ok {
		return repo.WebhookSubscriptionRecord{}, gorm.ErrRecordNotFound
	}
	rec.ConsecutiveFailures = 0
	rec.PausedBySystem = false
	rec.PausedReason = ""
	rec.Enabled = true
	f.subscriptions[id] = rec
	return rec, nil
}

func (f *fakeWebhookRepo) CountUserSubscriptions(_ context.Context, userID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var count int64
	for _, existing := range f.subscriptions {
		if existing.ScopeType == repo.WebhookScopeTypeUser && existing.ScopeID == userID {
			count++
		}
	}
	return count, nil
}

func (f *fakeWebhookRepo) SyncConfiguredSubscriptions(_ context.Context, records []repo.WebhookSubscriptionRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.syncConfiguredErr != nil {
		return f.syncConfiguredErr
	}
	f.synced = append([]repo.WebhookSubscriptionRecord(nil), records...)
	return nil
}

func (f *fakeWebhookRepo) DisableConfiguredNexusSubscriptions(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disabledNexus++
	return f.disabledNexus, nil
}

func (f *fakeWebhookRepo) ListDeliveries(context.Context, repo.WebhookDeliveryFilter) ([]repo.WebhookDeliveryRecord, int64, error) {
	return nil, 0, nil
}

func (f *fakeWebhookRepo) ListAllDeliveries(context.Context, repo.WebhookDeliveryFilter) ([]repo.WebhookDeliveryRecord, error) {
	return nil, nil
}

func (f *fakeWebhookRepo) FindDelivery(context.Context, string) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeWebhookRepo) CreateDeliveryWithAttempt(context.Context, repo.CreateWebhookDeliveryInput) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeWebhookRepo) ReplayDelivery(context.Context, string) (repo.WebhookDeliveryRecord, error) {
	return repo.WebhookDeliveryRecord{}, nil
}

func (f *fakeWebhookRepo) CreateEvent(_ context.Context, rec repo.WebhookEventRecord) (repo.WebhookEventRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createEventCalls++
	if f.createEventErr != nil {
		return repo.WebhookEventRecord{}, f.createEventErr
	}
	f.events = append(f.events, rec)
	return rec, nil
}

func (f *fakeWebhookRepo) DispatchPendingEvents(context.Context, int) (int, error) { return 0, nil }

func (f *fakeWebhookRepo) RecoverOrphanedDispatchedEvents(context.Context, int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recoverOrphanedCall++
	return 0, nil
}

func (f *fakeWebhookRepo) ClaimDueDeliveries(context.Context, int, int, int) ([]repo.WebhookDeliveryRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]repo.WebhookDeliveryRecord(nil), f.dueDeliveries...), nil
}

func (f *fakeWebhookRepo) RecoverStaleSendingDeliveries(context.Context, time.Duration, int) (int, error) {
	return 0, nil
}

func (f *fakeWebhookRepo) FindEventByEventID(_ context.Context, eventID string) (repo.WebhookEventRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.eventsByID != nil {
		return f.eventsByID[eventID], nil
	}
	for _, event := range f.events {
		if event.EventID == eventID {
			return event, nil
		}
	}
	return repo.WebhookEventRecord{}, nil
}

func (f *fakeWebhookRepo) CompleteDeliveryAttempt(_ context.Context, input repo.CompleteWebhookDeliveryAttemptInput) (repo.WebhookDeliveryRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completedAttempts = append(f.completedAttempts, input)
	for _, delivery := range f.dueDeliveries {
		if delivery.ID == input.DeliveryID {
			delivery.Status = input.Status
			delivery.ResponseStatus = input.ResponseStatus
			delivery.ResponseBodyHash = input.ResponseBodyHash
			delivery.ErrorMessage = input.ErrorMessage
			delivery.TraceID = input.TraceID
			delivery.RequestHash = input.RequestHash
			delivery.NextAttemptAt = input.NextAttemptAt
			return delivery, nil
		}
	}
	return repo.WebhookDeliveryRecord{
		ID:               input.DeliveryID,
		Status:           input.Status,
		ResponseStatus:   input.ResponseStatus,
		ResponseBodyHash: input.ResponseBodyHash,
		ErrorMessage:     input.ErrorMessage,
		TraceID:          input.TraceID,
		RequestHash:      input.RequestHash,
		NextAttemptAt:    input.NextAttemptAt,
	}, nil
}

func (f *fakeWebhookRepo) GetMetrics(context.Context) (repo.WebhookMetricsRecord, error) {
	return repo.WebhookMetricsRecord{}, nil
}

func (f *fakeWebhookRepo) CleanupRetention(context.Context, int, int, int) (repo.WebhookRetentionCleanupRecord, error) {
	return repo.WebhookRetentionCleanupRecord{}, nil
}

func newWebhookTestServiceContext(fake repo.WebhookRepository) *svc.ServiceContext {
	return &svc.ServiceContext{
		Config:      config.Config{Auth: config.AuthConfig{DisableMiddleware: true}},
		WebhookRepo: fake,
	}
}

func TestTaskResultWebhookSummaryDoesNotExposeResultText(t *testing.T) {
	summary, resultHash := taskResultWebhookSummary(
		`{"summary":"short summary","result_text":"full secret body"}`,
		`[{"type":"text","content":"fallback body"}]`,
	)
	if summary != "short summary" {
		t.Fatalf("summary = %q", summary)
	}
	if resultHash == "" || strings.Contains(resultHash, "full secret body") {
		t.Fatalf("unexpected result hash: %q", resultHash)
	}
}

func TestCreateSubscriptionStoresOnlySecretRef(t *testing.T) {
	fake := &fakeWebhookRepo{}
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(fake))

	created, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
		},
		Events: []string{"requirement.updated"},
		Auth: types.WebhookAuth{
			Type:   "hmac-sha256",
			Header: "X-Codrive-Signature",
			Secret: "env:CODRIVE_WEBHOOK_TEST_SECRET",
		},
		PayloadMode: repo.WebhookPayloadModeTransformed,
		PayloadTemplate: map[string]any{
			"provider":  "codrive",
			"transform": "nexus-codrive-v1",
		},
	})
	if err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	if created.Auth.SecretConfigured != true {
		t.Fatalf("secret should be marked configured: %#v", created.Auth)
	}
	if fake.created.SecretRef != "env:CODRIVE_WEBHOOK_TEST_SECRET" {
		t.Fatalf("secret ref should be opaque, got %q", fake.created.SecretRef)
	}
}

func TestCreateSubscriptionRejectsPlaintextSecret(t *testing.T) {
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "plain-secret"},
		PayloadMode: repo.WebhookPayloadModeTransformed,
		PayloadTemplate: map[string]any{
			"provider":  "codrive",
			"transform": "nexus-codrive-v1",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "env:VARIABLE") {
		t.Fatalf("expected plaintext secret rejection, got %v", err)
	}
}

func TestCreateSubscriptionEncryptsPlaintextSecretWhenKeyConfigured(t *testing.T) {
	fake := &fakeWebhookRepo{}
	svcCtx := newWebhookTestServiceContext(fake)
	svcCtx.Config.Webhook.SecretEncryptionKey = "test-key"
	logic := NewWebhookLogic(context.Background(), svcCtx)

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "plain-secret"},
		PayloadMode: repo.WebhookPayloadModeTransformed,
		PayloadTemplate: map[string]any{
			"provider":  "codrive",
			"transform": "nexus-codrive-v1",
		},
	})
	if err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	if fake.created.SecretCiphertext == "" || strings.Contains(fake.created.SecretCiphertext, "plain-secret") {
		t.Fatalf("secret should be encrypted, got %q", fake.created.SecretCiphertext)
	}
}

func TestCreateNexusSubscriptionAllowsRequiredCredentialHeaders(t *testing.T) {
	fake := &fakeWebhookRepo{}
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(fake))

	created, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
			Headers: map[string]string{
				"Authorization": "Bearer nexus-token",
				"x-api-key":     "nexus-api-key",
			},
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "env:CODRIVE_WEBHOOK_TEST_SECRET"},
		PayloadMode: repo.WebhookPayloadModeTransformed,
		PayloadTemplate: map[string]any{
			"provider":  "codrive",
			"transform": "nexus-codrive-v1",
		},
	})
	if err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	storedHeaders := jsonStringMap(fake.created.Headers)
	if storedHeaders["Authorization"] != "Bearer nexus-token" || storedHeaders["x-api-key"] != "nexus-api-key" {
		t.Fatalf("credential headers should be stored for nexus preset, got %#v", storedHeaders)
	}
	if _, ok := created.Target.Headers["Authorization"]; ok {
		t.Fatalf("credential headers should not be exposed in DTO: %#v", created.Target.Headers)
	}
}

func TestCreateCustomSubscriptionRejectsSensitiveHeaders(t *testing.T) {
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Custom",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetCustom,
		Target: types.WebhookTarget{
			URL:            "https://receiver.example/webhook",
			Method:         "POST",
			TimeoutSeconds: 10,
			Headers:        map[string]string{"Authorization": "Bearer bad"},
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "env:CODRIVE_WEBHOOK_TEST_SECRET"},
		PayloadMode: repo.WebhookPayloadModeStandard,
	})
	if err == nil || !strings.Contains(err.Error(), "sensitive header") {
		t.Fatalf("expected sensitive header error, got %v", err)
	}
}

func TestCreateNexusSubscriptionRejectsUnexpectedSensitiveHeaders(t *testing.T) {
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
			Headers:        map[string]string{"X-Nexus-Token": "bad"},
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "env:CODRIVE_WEBHOOK_TEST_SECRET"},
		PayloadMode: repo.WebhookPayloadModeTransformed,
		PayloadTemplate: map[string]any{
			"provider":  "codrive",
			"transform": "nexus-codrive-v1",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "sensitive header") {
		t.Fatalf("expected sensitive header error, got %v", err)
	}
}

func TestCreateSubscriptionDefaultsNexusPayloadModeToTransformed(t *testing.T) {
	fake := &fakeWebhookRepo{}
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(fake))

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
		},
		Events: []string{"requirement.updated"},
		Auth:   types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "env:CODRIVE_WEBHOOK_TEST_SECRET"},
		PayloadTemplate: map[string]any{
			"provider":  "codrive",
			"transform": "nexus-codrive-v1",
		},
	})
	if err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	if fake.created.PayloadMode != repo.WebhookPayloadModeTransformed {
		t.Fatalf("payloadMode = %q, want transformed", fake.created.PayloadMode)
	}
}

func TestWebhookEventCatalogIncludesDocumentedEvents(t *testing.T) {
	for _, event := range []string{
		"requirement.relation_changed",
		"requirement.comment_changed",
		"requirement.material_link_changed",
		"bug.created",
		"bug.updated",
		"bug.status_changed",
		"bug.comment_changed",
		"bug.deleted",
		"node.deleted",
		"work_item.created",
		"work_item.updated",
		"work_item.status_changed",
		"work_item.deleted",
	} {
		if !isAllowedWebhookEvent(event) {
			t.Fatalf("documented event %q should be configurable", event)
		}
	}
}

func TestWebhookEventCatalogRejectsUnknownEvents(t *testing.T) {
	for _, event := range []string{
		"bug.reopened",
		"unknown.created",
	} {
		if isAllowedWebhookEvent(event) {
			t.Fatalf("unknown event %q should not be configurable", event)
		}
	}
}

func TestCreateSubscriptionRejectsNexusWithoutTransformVersion(t *testing.T) {
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Nexus",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetNexusPlatform,
		Target: types.WebhookTarget{
			URL:            "https://nexus.example/webhook/integration/providers/Codrive",
			Method:         "POST",
			TimeoutSeconds: 10,
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature", Secret: "env:CODRIVE_WEBHOOK_TEST_SECRET"},
		PayloadMode: repo.WebhookPayloadModeTransformed,
		PayloadTemplate: map[string]any{
			"provider": "codrive",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "payloadTemplate.transform=nexus-codrive-v1") {
		t.Fatalf("expected transform version rejection, got %v", err)
	}
}

func TestCreateSubscriptionRejectsExecutablePayloadTemplate(t *testing.T) {
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))

	_, err := logic.CreateSubscription(types.CreateWebhookSubscriptionReq{
		Name:   "Custom",
		Scope:  types.WebhookScope{Type: "global"},
		Preset: repo.WebhookPresetCustom,
		Target: types.WebhookTarget{
			URL:            "https://receiver.example/webhook",
			Method:         "POST",
			TimeoutSeconds: 10,
		},
		Events:      []string{"requirement.updated"},
		Auth:        types.WebhookAuth{Type: "hmac-sha256", Header: "X-Codrive-Signature"},
		PayloadMode: repo.WebhookPayloadModeStandard,
		PayloadTemplate: map[string]any{
			"metadata": map[string]any{
				"transformScript": "return payload",
			},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "only static metadata") {
		t.Fatalf("expected executable payloadTemplate rejection, got %v", err)
	}
}

func TestWebhookDeliveryTraceIDFallsBackToEventTrace(t *testing.T) {
	got := webhookDeliveryTraceID(
		repo.WebhookDeliveryRecord{EventID: "event-1"},
		repo.WebhookEventRecord{EventID: "event-1", TraceID: "trace-from-event", CorrelationID: "corr-1"},
	)
	if got != "trace-from-event" {
		t.Fatalf("trace id = %q, want event trace", got)
	}

	got = webhookDeliveryTraceID(
		repo.WebhookDeliveryRecord{EventID: "event-1", TraceID: "trace-from-delivery"},
		repo.WebhookEventRecord{EventID: "event-1", TraceID: "trace-from-event"},
	)
	if got != "trace-from-delivery" {
		t.Fatalf("trace id = %q, want delivery trace", got)
	}
}

func TestSendWebhookSetsContractHeadersAndBody(t *testing.T) {
	t.Setenv("WEBHOOK_SECRET", "secret")
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))
	logic.httpClient = &http.Client{Timeout: 2 * time.Second}
	rawBody := []byte(`{"provider":"codrive","externalId":"req-1"}`)

	var gotBody map[string]any
	var gotSignature string
	var gotTimestamp string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		gotSignature = r.Header.Get("X-Codrive-Signature")
		gotTimestamp = r.Header.Get("X-Codrive-Timestamp")
		if r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("content-type = %q", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("X-Codrive-Event") != "requirement.updated" || r.Header.Get("X-Codrive-Event-Id") != "event-1" {
			t.Fatalf("unexpected event headers: %#v", r.Header)
		}
		if r.Header.Get("X-Codrive-Trace-Id") != "trace-1" {
			t.Fatalf("trace header = %q", r.Header.Get("X-Codrive-Trace-Id"))
		}
		if r.Header.Get("Idempotency-Key") != "codrive:event-1" {
			t.Fatalf("idempotency key = %q", r.Header.Get("Idempotency-Key"))
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	out := logic.sendWebhook(repo.WebhookSubscriptionRecord{
		URL:             server.URL,
		Method:          http.MethodPost,
		TimeoutSeconds:  2,
		SecretRef:       "env:WEBHOOK_SECRET",
		SignatureHeader: "X-Codrive-Signature",
	}, "event-1", "requirement.updated", "trace-1", "dlv-1", rawBody)
	if out.StatusCode != http.StatusAccepted || out.ErrorMessage != "" || out.ResponseHash == "" {
		t.Fatalf("sendWebhook = %+v", out)
	}
	if !out.Accepted {
		t.Fatal("原始 JSON 格式下 2xx 应视为成功（对标 GitLab）")
	}
	if out.Confirmed {
		t.Fatal("没有输出格式判据时不能声称已确认送达——页面据此写「对方已应答」而非「已送达」")
	}
	if out.Excerpt == "" {
		t.Fatal("对方回的话必须存下来，否则「回了 2xx 但没收下」在页面上不可见")
	}
	if gotBody["externalId"] != "req-1" {
		t.Fatalf("unexpected body: %#v", gotBody)
	}
	if gotSignature == "" || gotTimestamp == "" {
		t.Fatalf("missing signature/timestamp headers")
	}
	wantSignature := webhookpkg.SignHMACSHA256("secret", gotTimestamp, "event-1", rawBody)
	if gotSignature != wantSignature {
		t.Fatalf("signature = %q, want %q", gotSignature, wantSignature)
	}
}

func TestSendWebhookFallsBackTraceHeaderToEventID(t *testing.T) {
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))
	logic.httpClient = &http.Client{Timeout: 2 * time.Second}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Codrive-Trace-Id") != "event-1" {
			t.Fatalf("trace header = %q", r.Header.Get("X-Codrive-Trace-Id"))
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	out := logic.sendWebhook(repo.WebhookSubscriptionRecord{
		URL:            server.URL,
		Method:         http.MethodPost,
		TimeoutSeconds: 2,
	}, "event-1", "requirement.updated", "", "", []byte(`{"ok":true}`))
	if out.StatusCode != http.StatusAccepted || out.ErrorMessage != "" {
		t.Fatalf("sendWebhook = %+v", out)
	}
}

func TestRunDueDeliveriesProcessesClaimedDeliveries(t *testing.T) {
	var gotMu sync.Mutex
	gotEvents := map[string]bool{}
	arrivals := make(chan string, 2)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		eventID := r.Header.Get("X-Codrive-Event-Id")
		gotMu.Lock()
		gotEvents[eventID] = true
		gotMu.Unlock()
		arrivals <- eventID
		select {
		case <-release:
		case <-time.After(2 * time.Second):
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	eventPayload := func(eventID string) repo.JSONBytes {
		envelope := webhookpkg.BuildTestEnvelope(eventID, "requirement.updated", "req-1")
		raw, err := json.Marshal(envelope)
		if err != nil {
			t.Fatalf("marshal envelope: %v", err)
		}
		return repo.JSONBytes(raw)
	}
	fake := &fakeWebhookRepo{
		subscriptions: map[string]repo.WebhookSubscriptionRecord{
			"sub-1": {
				ID:             "sub-1",
				URL:            server.URL,
				Method:         http.MethodPost,
				TimeoutSeconds: 2,
				PayloadMode:    repo.WebhookPayloadModeStandard,
			},
		},
		eventsByID: map[string]repo.WebhookEventRecord{
			"event-1": {EventID: "event-1", EventType: "requirement.updated", Payload: eventPayload("event-1"), TraceID: "trace-1"},
			"event-2": {EventID: "event-2", EventType: "requirement.updated", Payload: eventPayload("event-2"), TraceID: "trace-2"},
		},
		dueDeliveries: []repo.WebhookDeliveryRecord{
			{ID: "delivery-1", SubscriptionID: "sub-1", EventID: "event-1", EventType: "requirement.updated", Status: repo.WebhookDeliverySending},
			{ID: "delivery-2", SubscriptionID: "sub-1", EventID: "event-2", EventType: "requirement.updated", Status: repo.WebhookDeliverySending},
		},
	}
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(fake))
	logic.httpClient = &http.Client{Timeout: 2 * time.Second}

	type result struct {
		processed int
		err       error
	}
	done := make(chan result, 1)
	go func() {
		processed, err := logic.RunDueDeliveries(10)
		done <- result{processed: processed, err: err}
	}()

	for i := 0; i < 2; i++ {
		select {
		case <-arrivals:
		case <-time.After(750 * time.Millisecond):
			close(release)
			t.Fatal("RunDueDeliveries did not start claimed deliveries concurrently")
		}
	}
	close(release)

	out := <-done
	if out.err != nil {
		t.Fatalf("RunDueDeliveries: %v", out.err)
	}
	processed := out.processed
	if processed != 2 {
		t.Fatalf("processed = %d, want 2", processed)
	}
	if len(fake.completedAttempts) != 2 {
		t.Fatalf("completed attempts = %#v", fake.completedAttempts)
	}
	for _, attempt := range fake.completedAttempts {
		if attempt.Status != repo.WebhookDeliverySucceeded || attempt.ResponseStatus != http.StatusAccepted || attempt.RequestHash == "" || attempt.ResponseBodyHash == "" {
			t.Fatalf("unexpected completed attempt: %#v", attempt)
		}
	}
	gotMu.Lock()
	defer gotMu.Unlock()
	if !gotEvents["event-1"] || !gotEvents["event-2"] {
		t.Fatalf("server did not receive both events: %#v", gotEvents)
	}
}

func TestRunDueDeliveriesSerializesSameObjectDeliveries(t *testing.T) {
	arrivals := make(chan string, 2)
	releaseFirst := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		eventID := r.Header.Get("X-Codrive-Event-Id")
		arrivals <- eventID
		if eventID == "event-1" {
			select {
			case <-releaseFirst:
			case <-time.After(2 * time.Second):
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	eventPayload := func(eventID string) repo.JSONBytes {
		envelope := webhookpkg.BuildTestEnvelope(eventID, "requirement.updated", "req-1")
		raw, err := json.Marshal(envelope)
		if err != nil {
			t.Fatalf("marshal envelope: %v", err)
		}
		return repo.JSONBytes(raw)
	}
	fake := &fakeWebhookRepo{
		subscriptions: map[string]repo.WebhookSubscriptionRecord{
			"sub-1": {
				ID:             "sub-1",
				URL:            server.URL,
				Method:         http.MethodPost,
				TimeoutSeconds: 2,
				PayloadMode:    repo.WebhookPayloadModeStandard,
			},
		},
		eventsByID: map[string]repo.WebhookEventRecord{
			"event-1": {EventID: "event-1", EventType: "requirement.updated", Payload: eventPayload("event-1"), TraceID: "trace-1"},
			"event-2": {EventID: "event-2", EventType: "requirement.updated", Payload: eventPayload("event-2"), TraceID: "trace-2"},
		},
		dueDeliveries: []repo.WebhookDeliveryRecord{
			{ID: "delivery-1", SubscriptionID: "sub-1", EventID: "event-1", EventType: "requirement.updated", ObjectType: "requirement", ObjectID: "req-1", Status: repo.WebhookDeliverySending},
			{ID: "delivery-2", SubscriptionID: "sub-1", EventID: "event-2", EventType: "requirement.updated", ObjectType: "requirement", ObjectID: "req-1", Status: repo.WebhookDeliverySending},
		},
	}
	logic := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(fake))
	logic.httpClient = &http.Client{Timeout: 2 * time.Second}

	done := make(chan error, 1)
	go func() {
		_, err := logic.RunDueDeliveries(10)
		done <- err
	}()

	select {
	case eventID := <-arrivals:
		if eventID != "event-1" {
			close(releaseFirst)
			t.Fatalf("first arrival = %s, want event-1", eventID)
		}
	case <-time.After(750 * time.Millisecond):
		close(releaseFirst)
		t.Fatal("first delivery did not arrive")
	}
	select {
	case eventID := <-arrivals:
		close(releaseFirst)
		t.Fatalf("second same-object delivery arrived before first completed: %s", eventID)
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseFirst)
	select {
	case eventID := <-arrivals:
		if eventID != "event-2" {
			t.Fatalf("second arrival = %s, want event-2", eventID)
		}
	case <-time.After(750 * time.Millisecond):
		t.Fatal("second delivery did not arrive after first completed")
	}
	if err := <-done; err != nil {
		t.Fatalf("RunDueDeliveries: %v", err)
	}
	if len(fake.completedAttempts) != 2 {
		t.Fatalf("completed attempts = %#v", fake.completedAttempts)
	}
}

func (f *fakeWebhookRepo) FindEventsByEventIDs(ctx context.Context, eventIDs []string) (map[string]repo.WebhookEventRecord, error) {
	out := map[string]repo.WebhookEventRecord{}
	for _, id := range eventIDs {
		if rec, err := f.FindEventByEventID(ctx, id); err == nil {
			out[id] = rec
		}
	}
	return out, nil
}

func (f *fakeWebhookRepo) ListDeliveryAttempts(context.Context, string) ([]repo.WebhookDeliveryAttemptRecord, error) {
	return nil, nil
}

func (f *fakeWebhookRepo) FindPreviousObjectSnapshot(context.Context, string, string, int64) (json.RawMessage, bool, error) {
	return nil, false, nil
}
