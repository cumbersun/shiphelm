package logic

import "gateai_aicp/apps/backend/internal/pkg/webhook"

func (l *WebhookLogic) validateWebhookTarget(raw, operation, subscriptionID string) error {
	err := webhook.NewTargetPolicy(l.svcCtx.Conf().Webhook.AllowedPrivateOrigins).ValidateSyntax(raw)
	if err != nil {
		l.Errorf("[webhook] target validation rejected stage=save operation=%s subscription_id=%s callback_url=%q reason=%q", operation, subscriptionID, webhook.TargetLogURL(raw), err.Error())
	}
	return err
}
