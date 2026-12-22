package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

func abeeTodoFormalLeaseName(environment, appID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(environment) + "|" + strings.TrimSpace(appID)))
	return "lark-abee-todo-" + hex.EncodeToString(sum[:12])
}

// RunAbeeTodoFormalLeasedLoop uses the existing DB lease heartbeat to prevent
// two Backend replicas from running the same app's inference concurrently.
// A completed window immediately permits another tick for backlog recovery;
// an error or idle result waits for the normal interval before retrying.
func RunAbeeTodoFormalLeasedLoop(ctx context.Context, lease larkAbeeLeaseStore, holder string,
	interval time.Duration, tick func(context.Context) (AbeeTodoFormalTickResult, error),
	onEvent func(string, ...any)) {
	if lease == nil || strings.TrimSpace(holder) == "" || tick == nil || interval <= 0 {
		return
	}
	runLarkAbeeWithLease(ctx, lease, holder, func(runCtx context.Context) error {
		for runCtx.Err() == nil {
			result, err := tick(runCtx)
			if err != nil && onEvent != nil && runCtx.Err() == nil {
				onEvent("[abee-todo] formal tick failed: %v", err)
			}
			if runCtx.Err() != nil {
				return nil
			}
			if err == nil && result.ProcessedGroups > 0 {
				continue
			}
			if !sleepOrDone(runCtx, interval) {
				return nil
			}
		}
		return nil
	}, onEvent)
}
