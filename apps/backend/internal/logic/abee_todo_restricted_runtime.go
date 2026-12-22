package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func newAbeeTodoRestrictedReply(s *svc.ServiceContext) (larkabee.RestrictedTodoReply, error) {
	if s == nil || !s.Config.LarkAbee.TodoLarkQueryEnabled {
		return nil, nil
	}
	conf := s.Config.LarkAbee
	expert := strings.TrimSpace(s.Config.Limen.TodoQueryExpertKey)
	if s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() || len(conf.AppSecret) < 16 || expert == "" || expert == strings.TrimSpace(s.Config.Limen.ExpertKey) || expert == strings.TrimSpace(s.Config.Limen.TodoExtractExpertKey) || expert == strings.TrimSpace(s.Config.Limen.TodoReviewExpertKey) {
		return nil, fmt.Errorf("restricted TODO query requires dedicated expert, database and Lark reader")
	}
	environment := webhookEnvironment(s)
	if environment == "test" && len(conf.TodoDebugChatIDs) == 0 {
		return nil, fmt.Errorf("test restricted TODO query requires pinned chats")
	}
	planner, err := newAbeeTodoLimenClient(s.Config, expert)
	if err != nil {
		return nil, err
	}
	messages, err := larkabee.NewLarkMessageLookup(larkabee.LarkChannelConfig{AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL})
	if err != nil {
		return nil, err
	}
	interval, err := abeeTodoMembershipRefreshInterval(conf.TodoMembershipRefreshMinutes)
	if err != nil {
		return nil, err
	}
	profiles, err := larkabee.NewLarkUserProfileLookup(larkabee.LarkChannelConfig{AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL})
	if err != nil {
		return nil, err
	}
	pages := &abeeTodoRestrictedPages{}
	store := repo.NewAbeeTodoRepository(s.DefaultDB)
	var inventory abeeTodoQueryInventory = store
	if environment == "test" {
		allowed := map[string]bool{}
		for _, chat := range conf.TodoDebugChatIDs {
			if !strings.HasPrefix(chat, "oc_") || allowed[chat] {
				return nil, fmt.Errorf("invalid restricted TODO test scope")
			}
			allowed[chat] = true
		}
		inventory = abeeTodoRestrictedInventory{inner: store, allowed: allowed}
	}
	return func(ctx context.Context, messageID, chatID, actor string) (string, error) {
		reply, err := runAbeeTodoRestrictedQuery(ctx, planner, messages, inventory, s.LarkAbeeOpenAPIClient, store, s.LarkAbeeOpenAPIClient, environment, conf.AppID, messageID, chatID, actor, []byte(conf.AppSecret), 2*interval, abeeTodoRestrictedOptions{pages: pages, profiles: profiles})
		if err != nil {
			return "暂时无法核实本次群待办的权限或实时状态，请稍后重试；这不代表没有任务。", nil
		}
		return reply, nil
	}, nil
}

type abeeTodoRestrictedInventory struct {
	inner   abeeTodoQueryInventory
	allowed map[string]bool
}

func (i abeeTodoRestrictedInventory) QueryChatCandidates(ctx context.Context, env, app string, now time.Time, age time.Duration, limit int, chat, actor string) ([]repo.AbeeDailyChatCandidate, bool, error) {
	rows, fresh, err := i.inner.QueryChatCandidates(ctx, env, app, now, age, limit, chat, actor)
	if err != nil {
		return nil, false, err
	}
	out := make([]repo.AbeeDailyChatCandidate, 0, len(rows))
	for _, row := range rows {
		if i.allowed[row.ChatID] {
			out = append(out, row)
		}
	}
	return out, fresh, nil
}
