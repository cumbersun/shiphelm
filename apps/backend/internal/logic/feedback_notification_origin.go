package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"net/url"
)

type feedbackNotificationOriginKey struct{}

func trustedFeedbackNotificationOrigin(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return ""
	}
	switch u.Host {
	case "gate-codriver-test.gatexsecurity.com", "gate-codriver.gatexsecurity.com", "gate-aicp-dev.gatexsecurity.com":
		return "https://" + u.Host
	}
	return ""
}

// WithFeedbackNotificationOrigin accepts only the existing Codrive site origins,
// never arbitrary Origin/forwarded-host values in a link sent by the bot.
func WithFeedbackNotificationOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, feedbackNotificationOriginKey{}, trustedFeedbackNotificationOrigin(origin))
}
func feedbackNotificationOrigin(ctx context.Context) string {
	value, _ := ctx.Value(feedbackNotificationOriginKey{}).(string)
	return value
}
func feedbackNotificationURL(ctx context.Context, service *svc.ServiceContext, id string, notice *FeedbackNotification) (string, error) {
	base := trustedFeedbackNotificationOrigin(notice.BaseURL)
	if base == "" && service.DefaultDB != nil {
		var err error
		base, err = (repo.FeedbackNotificationDeliveryRepository{DB: service.DefaultDB}).LatestBaseURL(ctx, id)
		if err != nil {
			return "", err
		}
		base = trustedFeedbackNotificationOrigin(base)
	}
	cfg := *service.Conf()
	if base != "" {
		cfg.LarkNotify.BoardBaseURL = base
	}
	return larknotify.ActivityObjectURL(&cfg, larknotify.ActivityObjectLink{ObjectType: "feedback", ObjectID: id, SpaceID: notice.SpaceID}), nil
}
