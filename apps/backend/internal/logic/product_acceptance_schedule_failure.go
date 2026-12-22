package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

// Do not block a timer or batch recovery on an external notification provider.
// Scheduling failures without an established run are logged and notified once;
// there is no separate persisted missed-occurrence state.
func reportAcceptanceScheduleFailure(ctx context.Context, s *svc.ServiceContext, store *productacceptance.Store, environment string, at time.Time, reason string) {
	current := s.ConfPtr()
	if !current.LarkNotify.Enabled || (current.LarkNotify.DMEnabled != nil && !*current.LarkNotify.DMEnabled) || s.UsersModel == nil || s.LarkOpenAPIClient == nil || !s.LarkOpenAPIClient.Ready() {
		return
	}
	go func() {
		noticeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		sender := acceptanceAlertSender{users: s.UsersModel, client: s.LarkOpenAPIClient, config: current}
		scope := productacceptance.AlertScope{Environment: environment, PolicyKey: acceptancePolicyKey, AlertRecipientUserKey: current.ProductAcceptanceReview.AlertRecipientKey()}
		if err := store.NotifyScheduleFailure(noticeCtx, scope, at, reason, sender); err != nil {
			logx.WithContext(ctx).Errorf("product acceptance immediate schedule notice failed: %v", err)
		}
	}()
}
