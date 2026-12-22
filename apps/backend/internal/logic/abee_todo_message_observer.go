package logic

import (
	"context"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"github.com/zeromicro/go-zero/core/logx"
)

type abeeTodoMessageCoordinateStore interface {
	ObserveMessage(context.Context, string, string, string, string, string, time.Time, time.Duration) error
}

func newAbeeTodoMessageObserver(previous func(context.Context, *channeltypes.NormalizedMessage) error, store abeeTodoMessageCoordinateStore,
	env, app string, allow []string, start, end time.Time, maxAge time.Duration,
) func(context.Context, *channeltypes.NormalizedMessage) error {
	allowed := map[string]bool{}
	for _, id := range allow {
		allowed[id] = true
	}
	return func(ctx context.Context, m *channeltypes.NormalizedMessage) error {
		var prior error
		if previous != nil {
			prior = previous(ctx, m)
		}
		if m == nil || m.ChatType != "group" || m.CreateTimeMs <= 0 || !strings.HasPrefix(m.UserID, "ou_") || (len(allowed) > 0 && !allowed[m.ChatID]) {
			return prior
		}
		created := time.UnixMilli(m.CreateTimeMs)
		if !start.IsZero() && (created.Before(start) || !created.Before(end)) {
			return prior
		}
		return errors.Join(prior, store.ObserveMessage(ctx, env, app, m.ChatID, m.MessageID, m.UserID, created, maxAge))
	}
}

func configureAbeeTodoMessageObserver(s *svc.ServiceContext, runtime *larkabee.RuntimeConfig) {
	if s == nil || s.DefaultDB == nil || runtime == nil || (!s.Config.LarkAbee.TodoEnabled && !s.Config.LarkAbee.TodoDebugEnabled) {
		return
	}
	conf := s.Config.LarkAbee
	env, app := webhookEnvironment(s), strings.TrimSpace(conf.AppID)
	var allow []string
	var start, end time.Time
	maxAge, err := abeeTodoFormalWorkerConfig(env, app, conf)
	if conf.TodoDebugEnabled {
		maxAge, err = abeeTodoDebugWorkerConfig(env, app, conf)
		allow = conf.TodoDebugChatIDs
		start, _ = time.Parse(time.RFC3339, conf.TodoDebugWindowStart)
		end, _ = time.Parse(time.RFC3339, conf.TodoDebugWindowEnd)
	}
	if err != nil {
		logx.Errorf("[abee-todo] passive coordinates disabled: invalid runtime scope")
		return
	}
	runtime.SilentObserver = newAbeeTodoMessageObserver(runtime.SilentObserver, repo.NewAbeeTodoThreadRepository(s.DefaultDB), env, app, allow, start, end, maxAge)
}
