package logic

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type abeeTodoStageTimeoutKey struct{}

// The outer lease owns cancellation; collection/extraction and audit each have
// a bounded stage, within a total of at most twice the configured group limit.
func newAbeeTodoGroupContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, 2*timeout)
	return context.WithValue(ctx, abeeTodoStageTimeoutKey{}, timeout), cancel
}
func newAbeeTodoStageContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout, _ := ctx.Value(abeeTodoStageTimeoutKey{}).(time.Duration)
	if timeout <= 0 {
		timeout = 8 * time.Minute
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= timeout {
		// Leave the caller time to durably record partial results after a child
		// stage expires; never detach the parent lease or extend its deadline.
		timeout = time.Until(deadline) * 9 / 10
	}
	return context.WithTimeout(ctx, timeout)
}

var errAbeeTodoReviewCheckpointPending = errors.New("validated extraction saved; independent review deadline")

func abeeTodoCheckpointReviewError(checkpoint abeeTodoExtractionCheckpoint, cause error) error {
	if checkpoint != nil && errors.Is(cause, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", errAbeeTodoReviewCheckpointPending, cause)
	}
	return cause
}

type abeeTodoCheckpointRepository interface {
	ExtractionCheckpoint(context.Context, string, string, string, string, string, []byte) ([]byte, error)
}
type abeeTodoRunCheckpoint struct {
	store                abeeTodoCheckpointRepository
	id, env, app, digest string
}

func (c abeeTodoRunCheckpoint) Load(ctx context.Context, key string) ([]byte, error) {
	return c.store.ExtractionCheckpoint(ctx, c.id, c.env, c.app, c.digest, key, nil)
}
func (c abeeTodoRunCheckpoint) Save(ctx context.Context, key string, raw []byte) ([]byte, error) {
	return c.store.ExtractionCheckpoint(ctx, c.id, c.env, c.app, c.digest, key, raw)
}
