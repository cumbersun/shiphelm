package logic

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestPublishUpdatedWorkItemWebhookEventUsesPersistedDescription(t *testing.T) {
	tests := []struct {
		name        string
		description string
	}{
		{name: "body", description: "<p>1231213121</p>"},
		{name: "empty", description: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeWebhookRepo{}
			svcCtx := &svc.ServiceContext{WebhookRepo: fake}
			now := time.Unix(1800000301, 0).UTC()
			wi := &model.WorkItems{
				Id:           "wi-updated-description",
				WorkItemType: "requirement",
				Title:        "需求方案设计",
				Description:  tt.description,
				Status:       "pending",
				CreatedAt:    now,
				UpdatedAt:    now,
			}

			if err := publishWorkItemWebhookEvent(context.Background(), svcCtx, wi, workItemWebhookContext{EventType: "work_item.updated"}); err != nil {
				t.Fatalf("publish updated work item webhook: %v", err)
			}
			var envelope webhook.CodriveEnvelope
			if err := json.Unmarshal(fake.events[0].Payload, &envelope); err != nil {
				t.Fatalf("decode envelope: %v", err)
			}
			if envelope.Payload["description"] != tt.description {
				t.Fatalf("description = %#v, want persisted value %#v", envelope.Payload["description"], tt.description)
			}
		})
	}
}
