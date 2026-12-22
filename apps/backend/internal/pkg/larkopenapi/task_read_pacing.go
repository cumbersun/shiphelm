package larkopenapi

import (
	"context"
	"time"
)

// Read pacing is shared by the app client, not per group or goroutine. The
// gate covers scheduling only, never HTTP, token refresh or task writes. A
// cooldown refuses reads promptly; it never parks the entire daily pipeline.
func (c *Client) waitTodoTaskRead(ctx context.Context) error {
	select {
	case c.taskReadGate <- struct{}{}:
		defer func() { <-c.taskReadGate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		c.taskReadMu.Lock()
		now := time.Now()
		if c.taskReadCooldown.After(now) {
			remaining := int(time.Until(c.taskReadCooldown).Seconds()) + 1
			c.taskReadMu.Unlock()
			return &TodoTaskRateLimitError{RetryAfterSeconds: remaining}
		}
		delay := c.taskReadNext.Sub(now)
		if delay <= 0 {
			c.taskReadNext = now.Add(time.Duration(c.cfg.TaskReadIntervalMillis) * time.Millisecond)
			c.taskReadMu.Unlock()
			return nil
		}
		c.taskReadMu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func (c *Client) deferTodoTaskReads(seconds int) {
	if seconds < 1 {
		seconds = 60
	}
	until := time.Now().Add(time.Duration(seconds) * time.Second)
	c.taskReadMu.Lock()
	if until.After(c.taskReadCooldown) {
		c.taskReadCooldown = until
	}
	c.taskReadMu.Unlock()
}
