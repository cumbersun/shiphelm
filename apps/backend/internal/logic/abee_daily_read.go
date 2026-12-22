package logic

import (
	"context"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

var ErrAbeeDailyReadForbidden = errors.New("current Lark group message is required")

type abeeDailyReadForbiddenError struct{ reason string }

func (e abeeDailyReadForbiddenError) Error() string { return ErrAbeeDailyReadForbidden.Error() }
func (e abeeDailyReadForbiddenError) Is(target error) bool {
	return target == ErrAbeeDailyReadForbidden
}

// AbeeDailyReadFailureReason returns a low-cardinality diagnostic reason without
// exposing user, message, or group identifiers. Public responses stay generic.
func AbeeDailyReadFailureReason(err error) string {
	var reason abeeDailyReadForbiddenError
	if errors.As(err, &reason) {
		return reason.reason
	}
	return ""
}

func dailyReadForbidden(reason string) error { return abeeDailyReadForbiddenError{reason: reason} }

func ReadAbeeDailySummaries(ctx context.Context, svcCtx *svc.ServiceContext, userID, messageID, startDate, endDate, taskTurnID string, exact *repo.AbeeDailyTimeRange) ([]AbeeDailyReadItem, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil || svcCtx.UsersModel == nil {
		return nil, dailyReadForbidden("backend_dependencies_unavailable")
	}
	if strings.TrimSpace(messageID) == "" && taskTurnID != "" {
		if svcCtx.Redis == nil {
			return nil, dailyReadForbidden("task_context_missing")
		}
		return readDailySummariesForTask(ctx, svcCtx.Redis, repo.NewAbeeDailyPublishedCardReader(svcCtx.DefaultDB), userID, taskTurnID, webhookEnvironment(svcCtx), svcCtx.Config.LarkAbee.AppID, startDate, endDate, time.Now(), exact)
	}
	cfg := larkabee.LarkChannelConfig{AppID: svcCtx.Config.LarkAbee.AppID, AppSecret: svcCtx.Config.LarkAbee.AppSecret, OpenBaseURL: svcCtx.Config.LarkAbee.OpenBaseURL}
	messages, err := larkabee.NewLarkMessageLookup(cfg)
	if err != nil {
		return nil, err
	}
	profiles, err := larkabee.NewLarkUserProfileLookup(cfg)
	if err != nil {
		return nil, err
	}
	return readDailySummariesForMessage(ctx, userID, messageID, startDate, endDate, webhookEnvironment(svcCtx), cfg.AppID, time.Now(), messages, larkabee.NewUserIdentityResolver(profiles, svcCtx.UsersModel), repo.NewAbeeDailyPublishedCardReader(svcCtx.DefaultDB), exact)
}

type AbeeDailyReadItem struct {
	SentAt      string `json:"sent_at,omitempty"`
	LocalDate   string `json:"local_date"`
	RunKind     string `json:"run_kind"`
	WindowStart string `json:"window_start"`
	WindowEnd   string `json:"window_end"`
	Text        string `json:"text"`
	MessageID   string `json:"message_id"`
	RecordType  string `json:"record_type"`
	Status      string `json:"status,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Count       int    `json:"count,omitempty"`
	TextOmitted bool   `json:"text_omitted,omitempty"`
	Preview     string `json:"preview,omitempty"`
}

func readDailySummariesForMessage(ctx context.Context, userID, messageID, startDate, endDate, environment, appID string, now time.Time, messages larkabee.LarkMessageLookup, resolver larkabee.UserIdentityResolver, cards repo.AbeeDailyPublishedCardReader, exact *repo.AbeeDailyTimeRange) ([]AbeeDailyReadItem, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, dailyReadForbidden("user_context_missing")
	}
	if strings.TrimSpace(messageID) == "" {
		return nil, dailyReadForbidden("message_id_missing")
	}
	if messages == nil || resolver == nil || cards == nil {
		return nil, dailyReadForbidden("lookup_dependencies_missing")
	}
	message, err := messages.GetMessage(ctx, messageID)
	if err != nil {
		return nil, dailyReadForbidden("lark_message_lookup_failed")
	}
	if message.ChatID == "" || message.SenderType != "user" || message.SenderID == "" {
		return nil, dailyReadForbidden("lark_message_scope_invalid")
	}
	if message.CreatedAt.IsZero() || now.Sub(message.CreatedAt) > 30*time.Minute || message.CreatedAt.After(now.Add(2*time.Minute)) {
		return nil, dailyReadForbidden("lark_message_time_invalid")
	}
	identity, err := resolver.Resolve(ctx, message.SenderID)
	if err != nil {
		return nil, dailyReadForbidden("user_identity_lookup_failed")
	}
	if identity.UserID != userID {
		return nil, dailyReadForbidden("user_identity_mismatch")
	}
	rows, err := cards.PublishedCards(ctx, environment, appID, message.ChatID, startDate, endDate, exact)
	if err != nil {
		return nil, err
	}
	outcomes, err := cards.ProcessingOutcomes(ctx, environment, appID, message.ChatID, startDate, endDate, now, exact)
	if err != nil {
		return nil, err
	}
	return append(dailyReadItems(rows), dailyProcessingItems(outcomes)...), nil
}

func dailyReadItems(rows []repo.AbeeDailyPublishedCard) []AbeeDailyReadItem {
	out := make([]AbeeDailyReadItem, 0, len(rows))
	for _, row := range rows {
		text := larkabee.VisibleCardText(row.Content)
		if text == "" {
			continue
		}
		item := AbeeDailyReadItem{LocalDate: row.LocalDate, RunKind: row.RunKind, WindowStart: row.WindowStart.In(abeeDailyZone).Format(time.RFC3339), WindowEnd: row.WindowEnd.In(abeeDailyZone).Format(time.RFC3339), Text: text, MessageID: row.MessageID, RecordType: "published"}
		if row.SentAt != nil && !row.SentAt.IsZero() {
			item.SentAt = row.SentAt.In(abeeDailyZone).Format(time.RFC3339)
		}
		out = append(out, item)
	}
	return out
}

func dailyProcessingItems(rows []repo.AbeeDailyProcessingOutcome) []AbeeDailyReadItem {
	out := make([]AbeeDailyReadItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, AbeeDailyReadItem{LocalDate: row.LocalDate, RunKind: row.RunKind, WindowStart: row.WindowStart.In(abeeDailyZone).Format(time.RFC3339), WindowEnd: row.WindowEnd.In(abeeDailyZone).Format(time.RFC3339), RecordType: "processing", Status: row.Status, Reason: row.Reason, Count: row.Count})
	}
	return out
}
