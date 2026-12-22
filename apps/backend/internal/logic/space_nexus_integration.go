package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func (l *LifecycleAPILogic) ensureNexusIntegrationForSpace(space repo.SpaceRecord) error {
	if l == nil || l.svcCtx == nil {
		return nil
	}
	conf := l.svcCtx.Conf().Webhook.Nexus
	if conf.Enabled == nil || !*conf.Enabled {
		return nil
	}
	if ready, reason := svc.NexusWebhookSubscriptionReady(*l.svcCtx.Conf()); !ready {
		l.Infof("[webhook/nexus] skip space subscription sync space_id=%s: %s", strings.TrimSpace(space.ID), reason)
		return nil
	}
	if l.svcCtx.WebhookRepo == nil {
		return fmt.Errorf("webhook repository is not configured")
	}
	spaceID := strings.TrimSpace(space.ID)
	if spaceID == "" {
		return fmt.Errorf("space id is required for nexus integration")
	}
	return l.syncNexusWebhookSubscription(space)
}

func (l *LifecycleAPILogic) ensureNexusIntegrationForProject(project lifecycleRequirementProjectContext) error {
	spaceID := strings.TrimSpace(project.SpaceID)
	if spaceID == "" {
		return nil
	}
	return l.ensureNexusIntegrationForSpace(repo.SpaceRecord{
		ID:     spaceID,
		Name:   strings.TrimSpace(project.SpaceName),
		Status: spaceStatusActive,
	})
}

func (l *LifecycleAPILogic) syncNexusWebhookSubscription(space repo.SpaceRecord) error {
	rec, err := svc.ConfiguredNexusWebhookSubscriptionForSpace(*l.svcCtx.Conf(), space)
	if err != nil {
		return err
	}
	if err := l.svcCtx.WebhookRepo.SyncConfiguredSubscriptions(l.ctx, []repo.WebhookSubscriptionRecord{rec}); err != nil {
		return err
	}
	recovered, err := l.svcCtx.WebhookRepo.RecoverOrphanedDispatchedEvents(l.ctx, 100)
	if err != nil {
		return err
	}
	if recovered > 0 {
		l.Infof("[webhook/nexus] recovered_orphaned_dispatched_events=%d space_id=%s", recovered, strings.TrimSpace(space.ID))
	}
	return nil
}
