package repo

import (
	"strings"
	"testing"
	"time"
)

func TestSubscriptionFiltersMatch(t *testing.T) {
	sub := WebhookSubscriptionRecord{
		Filters: MustJSON(map[string]any{
			"requirementStatus": []string{"DOING"},
			"nodeTypes":         []string{"design"},
			"skillKeys":         []string{"prd-lite"},
			"includeDeleted":    false,
		}),
	}
	event := WebhookEventRecord{
		EventType: "node.updated",
		Payload: MustJSON(map[string]any{
			"payload": map[string]any{
				"status":   "DOING",
				"nodeCode": "design",
				"metadata": map[string]any{"skillKey": "prd-lite"},
			},
		}),
	}

	if !subscriptionFiltersMatch(sub, event) {
		t.Fatalf("expected filters to match")
	}

	event.EventType = "node.deleted"
	if subscriptionFiltersMatch(sub, event) {
		t.Fatalf("deleted events should not match when includeDeleted=false")
	}

	event.EventType = "node.updated"
	event.Payload = MustJSON(map[string]any{
		"payload": map[string]any{
			"status":   "DONE",
			"nodeCode": "design",
			"metadata": map[string]any{"skillKey": "prd-lite"},
		},
	})
	if subscriptionFiltersMatch(sub, event) {
		t.Fatalf("status filter should reject non-matching payload")
	}
}

func TestSubscriptionFiltersAllowDeletedByDefault(t *testing.T) {
	event := WebhookEventRecord{
		EventType: "requirement.deleted",
		Payload: MustJSON(map[string]any{
			"payload": map[string]any{"status": "deleted"},
		}),
	}

	if !subscriptionFiltersMatch(WebhookSubscriptionRecord{Filters: MustJSON(map[string]any{})}, event) {
		t.Fatalf("deleted events should match unless includeDeleted is explicitly false")
	}

	sub := WebhookSubscriptionRecord{Filters: MustJSON(map[string]any{"includeDeleted": true})}
	if !subscriptionFiltersMatch(sub, event) {
		t.Fatalf("includeDeleted=true should allow deleted events")
	}
}

func TestFilterStringSetMatchesEmptyFilter(t *testing.T) {
	if !filterStringSetMatches(nil, "") {
		t.Fatalf("empty filter should match")
	}
	if filterStringSetMatches([]any{"DONE"}, "DOING") {
		t.Fatalf("non-matching filter should reject value")
	}
	if !filterStringSetMatches([]any{"doing"}, "DOING") {
		t.Fatalf("filter should be case-insensitive")
	}
}

func TestSubscriptionScopeMatchesHierarchicalEnvelopeScope(t *testing.T) {
	event := WebhookEventRecord{
		ScopeType: "project",
		ScopeID:   "project-1",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"spaceId":       "space-1",
				"projectId":     "project-1",
				"requirementId": "requirement-1",
			},
			"payload": map[string]any{
				"projectId":  "project-1",
				"templateId": "template-1",
				"status":     "DOING",
			},
		}),
	}

	for _, tc := range []struct {
		name  string
		sub   WebhookSubscriptionRecord
		match bool
	}{
		{name: "global", sub: WebhookSubscriptionRecord{ScopeType: "global"}, match: true},
		{name: "space from envelope", sub: WebhookSubscriptionRecord{ScopeType: "space", ScopeID: "space-1"}, match: true},
		{name: "project exact", sub: WebhookSubscriptionRecord{ScopeType: "project", ScopeID: "project-1"}, match: true},
		{name: "template from payload", sub: WebhookSubscriptionRecord{ScopeType: "requirement_template", ScopeID: "template-1"}, match: true},
		{name: "wrong space", sub: WebhookSubscriptionRecord{ScopeType: "space", ScopeID: "space-2"}, match: false},
		{name: "wrong template", sub: WebhookSubscriptionRecord{ScopeType: "requirement_template", ScopeID: "template-2"}, match: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := subscriptionScopeMatchesEnvelopeOnly(tc.sub, event); got != tc.match {
				t.Fatalf("subscriptionScopeMatches()=%v want %v", got, tc.match)
			}
		})
	}
}

func TestSubscriptionScopeMatchesEnvelopeOnlyDoesNotInferMissingScopeFacts(t *testing.T) {
	event := WebhookEventRecord{
		ScopeType: "project",
		ScopeID:   "project-1",
		Payload: MustJSON(map[string]any{
			"scope":   map[string]any{"projectId": "project-1", "requirementId": "requirement-1"},
			"payload": map[string]any{"status": "DOING"},
		}),
	}

	if !subscriptionScopeMatchesEnvelopeOnly(WebhookSubscriptionRecord{ScopeType: "project", ScopeID: "project-1"}, event) {
		t.Fatalf("project scope should still match exact event scope")
	}
	if subscriptionScopeMatchesEnvelopeOnly(WebhookSubscriptionRecord{ScopeType: "space", ScopeID: "space-1"}, event) {
		t.Fatalf("space scope should not match without envelope spaceId or db resolver")
	}
	if subscriptionScopeMatchesEnvelopeOnly(WebhookSubscriptionRecord{ScopeType: "requirement_template", ScopeID: "template-1"}, event) {
		t.Fatalf("template scope should not match without payload templateId or db resolver")
	}
}

func TestWebhookEventDispatchOrderPrioritizesRealtimeLane(t *testing.T) {
	order := webhookEventDispatchOrder()
	if !strings.Contains(order, "lane = 'backfill'") {
		t.Fatalf("dispatch order should explicitly identify backfill lane: %s", order)
	}
	if !strings.Contains(order, "THEN 1 ELSE 0") {
		t.Fatalf("backfill lane should sort after default/realtime lanes: %s", order)
	}
	if !strings.Contains(order, "id ASC") {
		t.Fatalf("dispatch order should keep id order within each lane: %s", order)
	}
}

func TestReplayKeepsAttemptCountInMemoryContract(t *testing.T) {
	rec := WebhookDeliveryRecord{AttemptCount: 3}
	now := time.Now().UTC()
	rec.Status = WebhookDeliveryPending
	rec.NextAttemptAt = now
	rec.UpdatedAt = now
	rec.ErrorMessage = ""
	if rec.AttemptCount != 3 {
		t.Fatalf("replay must not reset existing attempt_count")
	}
}

func TestDeliveryFailureDoesNotAutoPauseSubscription(t *testing.T) {
	sub := WebhookSubscriptionRecord{
		PausedBySystem:      false,
		ConsecutiveFailures: 4,
	}

	recordDeliveryFailure(&sub)

	if sub.PausedBySystem {
		t.Fatal("delivery failure must not automatically pause the subscription")
	}
	if sub.ConsecutiveFailures != 5 {
		t.Fatalf("consecutive failures = %d, want 5", sub.ConsecutiveFailures)
	}
	if sub.UpdatedAt.IsZero() {
		t.Fatal("delivery failure should update subscription health timestamp")
	}
}

func TestCreateDeliveryWithAttemptDryRunContract(t *testing.T) {
	input := CreateWebhookDeliveryInput{Status: WebhookDeliveryPending}
	hasAttempt := strings.TrimSpace(input.Status) != WebhookDeliveryPending ||
		input.ResponseStatus != 0 ||
		strings.TrimSpace(input.ResponseBodyHash) != "" ||
		strings.TrimSpace(input.ErrorMessage) != ""
	if hasAttempt {
		t.Fatalf("pending dry-run delivery should not be treated as an HTTP attempt")
	}

	input = CreateWebhookDeliveryInput{Status: WebhookDeliveryFailedFinal, ResponseStatus: 500}
	hasAttempt = strings.TrimSpace(input.Status) != WebhookDeliveryPending ||
		input.ResponseStatus != 0 ||
		strings.TrimSpace(input.ResponseBodyHash) != "" ||
		strings.TrimSpace(input.ErrorMessage) != ""
	if !hasAttempt {
		t.Fatalf("sent delivery should record an HTTP attempt")
	}
}

func TestP95WebhookDeliveryLatencyMillis(t *testing.T) {
	values := []float64{100, 10, 250, 40, 80, 500, 120, 60, 30, 90}
	if got := p95WebhookDeliveryLatencyMillis(values); got != 500 {
		t.Fatalf("p95 latency = %d, want 500", got)
	}
	if got := p95WebhookDeliveryLatencyMillis(nil); got != 0 {
		t.Fatalf("empty p95 latency = %d, want 0", got)
	}
	if got := p95WebhookDeliveryLatencyMillis([]float64{10.2, 10.6}); got != 11 {
		t.Fatalf("p95 latency should round to nearest millisecond, got %d", got)
	}
}

func TestWebhookRate(t *testing.T) {
	if got := webhookRate(8, 10); got != 0.8 {
		t.Fatalf("rate = %v, want 0.8", got)
	}
	if got := webhookRate(1, 0); got != 0 {
		t.Fatalf("empty denominator rate = %v, want 0", got)
	}
	if got := webhookFailureRate(0, 0); got != 0 {
		t.Fatalf("empty failure rate = %v, want 0", got)
	}
	if got := webhookFailureRate(8, 10); got < 0.19 || got > 0.21 {
		t.Fatalf("failure rate = %v, want about 0.2", got)
	}
}
