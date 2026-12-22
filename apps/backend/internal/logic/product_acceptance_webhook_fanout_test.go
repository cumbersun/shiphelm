package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestAcceptancePrivateObjectsHaveNoPersonalWebhookAudience(t *testing.T) {
	for _, objectType := range []string{
		"product_acceptance_candidate", "product_acceptance_run", "product_acceptance_selection",
		"product_acceptance_snapshot", "product_acceptance_claim", "product_acceptance_delivery",
		"product_acceptance_diagnostic", "product_acceptance_source_change", "product_acceptance_identity_change",
	} {
		t.Run(objectType, func(t *testing.T) {
			eventType := objectType + ".updated"
			if webhook.IsSupportedEventType(eventType) {
				t.Fatal("private event exposed in subscription catalog", eventType)
			}
			if _, err := webhook.NormalizeEventTypes([]string{"requirement.updated", eventType}); err == nil {
				t.Fatal("subscription accepted private event", eventType)
			}
			repository := &fakeWebhookRepo{}
			svcCtx := newWebhookTestServiceContext(repository)
			logic := NewWebhookLogic(context.Background(), svcCtx)
			// No audience override: exercise the production related-party
			// resolver. A stale/externally seeded subscription cannot make
			// a private object a requirement or grant it a personal audience.
			resolver := NewWebhookAudienceResolver(context.Background(), svcCtx)
			if got := resolver.UsersToNotify(objectType, "private-object", []string{"execution-pd", "pmo", "admin"}); len(got) != 0 {
				t.Fatal("private object acquired audience", got)
			}
			payload, err := json.Marshal(map[string]any{"eventType": eventType, "object": map[string]any{"type": objectType, "id": "private-object"}, "payload": map[string]any{"reviewerId": "unpublished-reviewer", "requirementId": "unpublished-requirement", "frozenFacts": "private-facts"}})
			if err != nil {
				t.Fatal(err)
			}
			row := repo.NexusOutboxRow{ID: 41, EventType: eventType, ObjectType: objectType, ObjectID: "private-object", Payload: payload}
			events, _ := json.Marshal([]string{eventType})
			var subs []repo.WebhookSubscriptionRecord
			for _, user := range []string{"execution-pd", "pmo", "admin"} {
				subs = append(subs, repo.WebhookSubscriptionRecord{ID: "subscription-" + user, ScopeID: user, Events: repo.JSONBytes(events)})
			}
			plan := logic.planUserFanout([]repo.NexusOutboxRow{row}, subs)
			if len(plan.Items) != 0 {
				t.Fatal("private payload planned for delivery", plan)
			}
			if plan.SkipSummary != "audience_empty:"+eventType+"=1" {
				t.Fatal("missing fail-closed fanout outcome", plan.SkipSummary)
			}
			enabled := true
			svcCtx.Config.Webhook.UserSubscriptions.Enabled = &enabled
			repository.outboxRows = []repo.NexusOutboxRow{row}
			repository.subscriptions = map[string]repo.WebhookSubscriptionRecord{}
			for _, sub := range subs {
				sub.ScopeType = repo.WebhookScopeTypeUser
				sub.Enabled = true
				repository.subscriptions[sub.ID] = sub
			}
			created, err := logic.FanoutUserSubscriptions()
			if err != nil || created != 0 || repository.fanoutOffset != row.ID || len(repository.fanoutItems) != 0 {
				t.Fatal("private row queued or offset stalled", created, err, repository.fanoutOffset, repository.fanoutItems)
			}
			if repeated, err := logic.FanoutUserSubscriptions(); err != nil || repeated != 0 || repository.fanoutOffset != row.ID || len(repository.fanoutItems) != 0 {
				t.Fatal("private row replay generated delivery", repeated, err)
			}

		})
	}
}
