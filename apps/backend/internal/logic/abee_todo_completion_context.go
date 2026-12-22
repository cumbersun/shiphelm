package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/svc"
	"time"
)

// Configuration availability is intentionally separate from per-Task/source/
// actor eligibility and from the completion consumer's actual write receipt.
func newAbeeTodoDoneConfiguredContext(s *svc.ServiceContext, appID string) func(context.Context) bool {
	if s == nil || s.DefaultDB == nil || appID == "" {
		return nil
	}
	return func(ctx context.Context) bool {
		turn := larkabee.TurnContextFrom(ctx)
		if turn.MessageID == "" || turn.ChatID == "" {
			return false
		}
		c := s.Conf().LarkAbee
		if c.AppID != appID {
			return false
		}
		now := time.Now()
		settings, err := resolveAbeeTodoDoneSettings(webhookEnvironment(s), appID, c, now)
		if err != nil || !settings.writesAllowed(now) {
			return false
		}
		if settings.scope.AllChats {
			return true // Actual writes still require current source, membership and owner proof.
		}
		for _, chat := range settings.scope.ChatIDs {
			if chat == turn.ChatID {
				return true
			}
		}
		return false
	}
}
