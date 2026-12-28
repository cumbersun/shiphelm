package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"net/url"
)

type feedbackNotificationOriginKey struct{}

func trustedFeedbackNotificationOrigin(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" || u.Opaque != "" {
		return ""
	}
	return origin
}

// WithFeedbackNotificationOrigin accepts only the existing Codrive site origins,
// never arbitrary Origin/forwarded-host values in a link sent by the bot.
func WithFeedbackNotificationOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, feedbackNotificationOriginKey{}, origin)
}
func feedbackNotificationOrigin(ctx context.Context) string {
	value, _ := ctx.Value(feedbackNotificationOriginKey{}).(string)
	return value
}
func feedbackNotificationURL(ctx context.Context, service *svc.ServiceContext, id string, notice *FeedbackNotification) (string, error) {
	cfg := *service.Conf()
	cfg.LarkNotify.BoardBaseURL = trustedFeedbackNotificationOrigin(cfg.LarkNotify.BoardBaseURL)
	return larknotify.ActivityObjectURL(&cfg, larknotify.ActivityObjectLink{ObjectType: "feedback", ObjectID: id, SpaceID: notice.SpaceID}), nil
}
