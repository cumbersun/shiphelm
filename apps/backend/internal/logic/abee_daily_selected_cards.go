package logic

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// The model only chooses IDs. This fresh read is bound to the original actor,
// actual current question and current group membership, with no model rerun.
func readSelectedDailyCardsForMessage(ctx context.Context, user, question, chat, environment, app string, ids []string, now time.Time, sources dailyObjectSources, resolver larkabee.UserIdentityResolver, cards repo.AbeeDailySelectedCardReader) (map[string]string, error) {
	if strings.TrimSpace(user) == "" || question == "" || chat == "" || sources == nil || resolver == nil || cards == nil || len(ids) == 0 || len(ids) > 20 {
		return nil, dailyReadForbidden("selected_card_scope_missing")
	}
	rows, err := sources.GetMessageContents(ctx, question)
	if err != nil || len(rows) != 1 {
		return nil, dailyReadForbidden("selected_card_question_unavailable")
	}
	m := rows[0]
	ms, err := strconv.ParseInt(m.CreateTime, 10, 64)
	if err != nil || ms <= 0 || m.MessageID != question || m.Deleted || m.ChatID != chat || m.Sender.SenderType != "user" || m.Sender.ID == "" || strings.TrimSpace(m.Body.Content) == "" {
		return nil, dailyReadForbidden("selected_card_question_invalid")
	}
	at := time.UnixMilli(ms)
	if now.Sub(at) > 30*time.Minute || at.After(now.Add(2*time.Minute)) {
		return nil, dailyReadForbidden("selected_card_question_expired")
	}
	identity, err := resolver.Resolve(ctx, m.Sender.ID)
	if err != nil || identity.UserID != user {
		return nil, dailyReadForbidden("selected_card_actor_changed")
	}
	members, err := sources.ListChatMemberOpenIDs(ctx, chat)
	if err != nil {
		return nil, dailyReadForbidden("selected_card_membership_unavailable")
	}
	joined := false
	for _, id := range members {
		if id == m.Sender.ID {
			joined = true
		}
	}
	if !joined {
		return nil, dailyReadForbidden("selected_card_actor_left")
	}
	frozen, err := cards.SelectedPublishedCards(ctx, environment, app, chat, ids)
	if err != nil {
		return nil, err
	}
	if len(frozen) != len(ids) {
		return nil, fmt.Errorf("selected published cards unavailable in current group")
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		if id == "" || wanted[id] {
			return nil, fmt.Errorf("duplicate selected card")
		}
		wanted[id] = true
	}
	out := map[string]string{}
	for _, row := range frozen {
		text := larkabee.VisibleCardText(row.Content)
		if !wanted[row.MessageID] || out[row.MessageID] != "" || strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("invalid selected frozen card")
		}
		out[row.MessageID] = text
	}
	return out, nil
}

func newAbeeDailySelectedCardReplay(s *svc.ServiceContext) func(context.Context, larkabee.AskInput, []string) (map[string]string, error) {
	if s == nil || s.DefaultDB == nil || s.UsersModel == nil || s.LarkAbeeOpenAPIClient == nil {
		return nil
	}
	c := s.Conf().LarkAbee
	profiles, err := larkabee.NewLarkUserProfileLookup(larkabee.LarkChannelConfig{AppID: c.AppID, AppSecret: c.AppSecret, OpenBaseURL: c.OpenBaseURL})
	if err != nil {
		return nil
	}
	resolver := larkabee.NewUserIdentityResolver(profiles, s.UsersModel)
	reader := repo.NewAbeeDailySelectedCardReader(s.DefaultDB)
	return func(ctx context.Context, in larkabee.AskInput, ids []string) (map[string]string, error) {
		turn := larkabee.TurnContextFrom(ctx)
		return readSelectedDailyCardsForMessage(ctx, in.UserID, turn.MessageID, turn.ChatID, webhookEnvironment(s), c.AppID, ids, time.Now(), s.LarkAbeeOpenAPIClient, resolver, reader)
	}
}
