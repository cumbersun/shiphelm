package larkopenapi

import (
	"context"
	"fmt"
	"time"
)

// The Task dispatcher has one app-scoped lease. This gate spaces outbound POSTs
// from its concurrent workers, after token refresh and before any HTTP write.
func (c *Client) waitTodoTaskCreate(ctx context.Context) error {
	unsent := func() error {
		return fmt.Errorf("task create wait cancelled before POST: %w", &TodoTaskRateLimitError{RetryAfterSeconds: 60})
	}
	select {
	case c.taskCreateGate <- struct{}{}:
		defer func() { <-c.taskCreateGate }()
	case <-ctx.Done():
		return unsent()
	}
	if delay := time.Until(c.taskCreateNext); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return unsent()
		}
	}
	if ctx.Err() != nil {
		return unsent()
	}
	c.taskCreateNext = time.Now().Add(time.Duration(c.cfg.TaskCreateIntervalMillis) * time.Millisecond)
	return nil
}
