package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

func abeeTodoRecallObserverEnabled(conf config.LarkAbeeConf) bool {
	return conf.TodoEnabled || conf.TodoDebugEnabled || conf.TodoTaskCleanupEnabled
}

type abeeTodoRecallStore interface {
	CancelSource(context.Context, string, string, string, string) ([]repo.AbeeTodoItem, error)
}

// newAbeeTodoRecallObserver adds the durable TODO tombstone to the existing
// daily observer. Each observer runs even if the other fails, preserving both
// recovery paths when the Lark event is retried.
func newAbeeTodoRecallObserver(previous func(context.Context, string, string, time.Time) error, store abeeTodoRecallStore, environment, appID string, debugChatIDs []string) func(context.Context, string, string, time.Time) error {
	allow := make(map[string]bool, len(debugChatIDs))
	for _, id := range debugChatIDs {
		allow[id] = true
	}
	return func(ctx context.Context, chatID, messageID string, recalled time.Time) error {
		var previousErr error
		if previous != nil {
			previousErr = previous(ctx, chatID, messageID, recalled)
		}
		if !strings.HasPrefix(chatID, "oc_") || strings.TrimSpace(messageID) == "" || (len(allow) > 0 && !allow[chatID]) {
			return previousErr
		}
		if store == nil || environment == "" || appID == "" {
			return errors.Join(previousErr, fmt.Errorf("Abee TODO recall store or scope is unavailable"))
		}
		_, err := store.CancelSource(ctx, environment, appID, chatID, messageID)
		return errors.Join(previousErr, err)
	}
}
