package logic

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type abeeReactionSourceRecallStore interface {
	ObserveSourceRecall(context.Context, string, string) (bool, error)
}

func newAbeeReactionRecallObserver(previous func(context.Context, string, string, time.Time) error, r *abeeReactionReconciler, store abeeReactionSourceRecallStore) func(context.Context, string, string, time.Time) error {
	return func(ctx context.Context, chatID, messageID string, recalledAt time.Time) error {
		var priorErr error
		if previous != nil {
			priorErr = previous(ctx, chatID, messageID, recalledAt)
		}
		if r == nil || store == nil || !r.allows(chatID) {
			return priorErr
		}
		if messageID == "" || recalledAt.IsZero() {
			return errors.Join(priorErr, fmt.Errorf("invalid reaction source recall evidence"))
		}
		generation, err := r.authorize(ctx, chatID)
		if err != nil || generation < 1 {
			return errors.Join(priorErr, fmt.Errorf("reaction recall membership unavailable"))
		}
		_, err = store.ObserveSourceRecall(ctx, chatID, messageID)
		return errors.Join(priorErr, err)
	}
}
