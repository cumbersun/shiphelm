package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestSuppressNexusArtifactDelivery(t *testing.T) {
	t.Parallel()
	nexusSubscription := repo.WebhookSubscriptionRecord{Preset: repo.WebhookPresetNexusPlatform}
	for _, eventType := range []string{"artifact.created", "artifact.updated", "artifact.deleted"} {
		if !suppressNexusArtifactDelivery(nexusSubscription, eventType) {
			t.Fatalf("Nexus webhook delivery %s must be suppressed", eventType)
		}
	}
	if suppressNexusArtifactDelivery(nexusSubscription, "task.completed") {
		t.Fatal("non-artifact Nexus webhook delivery must remain enabled")
	}
	if suppressNexusArtifactDelivery(repo.WebhookSubscriptionRecord{Preset: "custom"}, "artifact.created") {
		t.Fatal("custom artifact webhook delivery must remain enabled")
	}
}
