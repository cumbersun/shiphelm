package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type abeeReactionSettings struct {
	allChats                   bool
	chatIDs                    []string
	maxItems, limit            int
	interval, membershipMaxAge time.Duration
}

func resolveAbeeReactionSettings(environment, appID string, c config.LarkAbeeConf) (abeeReactionSettings, error) {
	s := abeeReactionSettings{allChats: environment == "prod" || environment == "test", chatIDs: append([]string(nil), c.MessageReactionsChatIDs...), maxItems: c.MessageReactionsMaxItems, limit: c.MessageReactionsBatchSize}
	if s.allChats {
		s.chatIDs = nil // Membership authorization below still applies to every source.
	}
	seconds := c.MessageReactionsPollIntervalSeconds
	if seconds == 0 {
		seconds = 60
	}
	if s.maxItems == 0 {
		s.maxItems = 100
	}
	if s.limit == 0 {
		s.limit = 4
	}
	refresh, err := abeeTodoMembershipRefreshInterval(c.TodoMembershipRefreshMinutes)
	if err != nil {
		return s, err
	}
	s.membershipMaxAge = 2 * refresh
	s.interval = time.Duration(seconds) * time.Second
	if !c.MessageReactionsEnabled || strings.TrimSpace(appID) == "" || appID != strings.TrimSpace(appID) || (environment != "test" && environment != "pre" && environment != "prod") || len(s.chatIDs) > 16 || (environment != "prod" && !s.allChats && len(s.chatIDs) == 0) || s.maxItems < 1 || s.maxItems > 1000 || s.limit < 1 || s.limit > 16 || seconds < 10 || seconds > 3600 {
		return s, fmt.Errorf("reaction evidence requires explicit bounded app/chat scope")
	}
	if s.allChats && ((environment != "prod" && environment != "test") || len(s.chatIDs) != 0) {
		return s, fmt.Errorf("all-chat reactions require an unpinned supported environment")
	}
	seen := map[string]bool{}
	for _, id := range s.chatIDs {
		if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || id != strings.TrimSpace(id) || seen[id] {
			return s, fmt.Errorf("invalid reaction chat scope")
		}
		seen[id] = true
	}
	return s, nil
}

type abeeReactionQueue interface {
	Claim(context.Context, int, int) ([]repo.AbeeReactionClaim, error)
	ScheduleTodoRefreshes(context.Context, time.Duration, time.Duration, int, int) (int64, error)
}
type abeeReactionTickResult struct{ Claimed, Applied, Recalled, Failed int }

func runAbeeReactionTick(ctx context.Context, r *abeeReactionReconciler, q abeeReactionQueue, s abeeReactionSettings) (abeeReactionTickResult, error) {
	var result abeeReactionTickResult
	if !r.ready() || q == nil || s.limit < 1 || s.limit > 16 {
		return result, fmt.Errorf("reaction tick unavailable")
	}
	if _, err := q.ScheduleTodoRefreshes(ctx, s.interval, s.membershipMaxAge, 7, s.limit); err != nil {
		return result, err
	}
	for range s.limit {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		// Do not lease an entire batch before sequential remote reads: the last
		// message could lose its lease before processing begins.
		claims, err := q.Claim(ctx, 1, 60)
		if err != nil {
			return result, err
		}
		if len(claims) == 0 {
			break
		}
		if len(claims) != 1 {
			return result, fmt.Errorf("reaction claim exceeded bounded request")
		}
		result.Claimed++
		readCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = r.refresh(readCtx, claims[0])
		cancel()
		if errors.Is(err, errAbeeReactionSourceRecalled) {
			result.Recalled++
		} else if err != nil {
			result.Failed++
		} else {
			result.Applied++
		}
	}
	return result, nil
}

func newAbeeReactionReconciler(s *svc.ServiceContext) (*abeeReactionReconciler, *repo.AbeeReactionRepository, abeeReactionSettings, error) {
	if s == nil || !s.Config.LarkAbee.MessageReactionsEnabled {
		return nil, nil, abeeReactionSettings{}, nil
	}
	c := s.Config.LarkAbee
	env := webhookEnvironment(s)
	settings, err := resolveAbeeReactionSettings(env, c.AppID, c)
	if err != nil {
		return nil, nil, settings, err
	}
	if s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() {
		return nil, nil, settings, fmt.Errorf("reaction evidence dependencies unavailable")
	}
	store := repo.NewAbeeReactionRepository(s.DefaultDB, env, c.AppID, settings.chatIDs)
	if settings.allChats {
		store = repo.NewAbeeAllChatReactionRepository(s.DefaultDB, env, c.AppID)
	}
	members := repo.NewAbeeGroupMembershipRepository(s.DefaultDB)
	r := &abeeReactionReconciler{allChats: settings.allChats, environment: env, appID: c.AppID, chatIDs: settings.chatIDs, maxItems: settings.maxItems, api: s.LarkAbeeOpenAPIClient, store: store, authorize: func(ctx context.Context, chat string) (int, error) {
		m, err := members.Status(ctx, env, c.AppID, chat, time.Now(), settings.membershipMaxAge)
		if err != nil || m.State != repo.AbeeGroupJoined || m.Generation < 1 {
			return 0, fmt.Errorf("reaction membership not verified")
		}
		return m.Generation, nil
	}}
	return r, store, settings, nil
}

// StartAbeeMessageReactionWorker collects evidence only. Recognition, remote
// Task mutation and daily content selection consume it through separate gates.
func StartAbeeMessageReactionWorker(ctx context.Context, s *svc.ServiceContext) {
	r, store, settings, err := newAbeeReactionReconciler(s)
	if err != nil {
		logx.Severef("[abee-reaction] disabled: invalid scope or dependencies")
		return
	}
	if r == nil {
		return
	}
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "reaction-" + abeeTodoFormalLeaseName(r.environment, r.appID)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		for runCtx.Err() == nil {
			result, tickErr := runAbeeReactionTick(runCtx, r, store, settings)
			if tickErr != nil && runCtx.Err() == nil {
				logx.Errorf("[abee-reaction] tick failed; claimed=%d failed=%d", result.Claimed, result.Failed)
			}
			if result.Claimed > 0 {
				logx.Infof("[abee-reaction] claimed=%d applied=%d recalled=%d failed=%d", result.Claimed, result.Applied, result.Recalled, result.Failed)
			}
			if !sleepOrDone(runCtx, 10*time.Second) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
