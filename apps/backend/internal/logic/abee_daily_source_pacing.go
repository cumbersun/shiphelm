package logic

import (
	"context"
	"sync"
	"time"
)

const (
	// Lark allows about 1000 message reads a minute for the whole app. Leave the
	// rest for TODO recognition, which reads messages at the same time of day.
	abeeDailySourceReadInterval = 85 * time.Millisecond
	// Few deliveries verify at once, so each finishes inside its own budget.
	abeeDailyPublicationChecks = 3
	// The last attempts stay reserved for failures after the source check.
	abeeDailySourceCheckAttempts = 3
)

// Formal and ordinary deliveries run in one leader process and share one Lark quota.
var (
	abeeDailySharedSourcePacer = &abeeDailySourcePacer{interval: abeeDailySourceReadInterval}
	abeeDailySharedSourceGate  = make(chan struct{}, abeeDailyPublicationChecks)
)

// abeeDailySourcePacer spaces message reads and stops all of them while Lark
// refuses this minute's quota. A nil pacer does not limit reads.
type abeeDailySourcePacer struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
	resume   time.Time
}

// wait reserves one read. It fails at once when the turn would come after the
// caller's deadline, so a full queue never consumes the caller's whole budget.
func (p *abeeDailySourcePacer) wait(ctx context.Context) error {
	if p == nil {
		return ctx.Err()
	}
	p.mu.Lock()
	at := time.Now()
	for _, t := range []time.Time{p.next, p.resume} {
		if t.After(at) {
			at = t
		}
	}
	if deadline, ok := ctx.Deadline(); ok && at.After(deadline) {
		p.mu.Unlock()
		return context.DeadlineExceeded
	}
	p.next = at.Add(p.interval)
	p.mu.Unlock()
	return sleepUntilAbeeDaily(ctx, at)
}

// pause holds every read until the next minute, when Lark resets the quota.
func (p *abeeDailySourcePacer) pause(now time.Time) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if resume := now.Truncate(time.Minute).Add(time.Minute + time.Second); resume.After(p.resume) {
		p.resume = resume
	}
}

// waitResume keeps a due draft unclaimed while reads are paused, so waiting
// spends neither its lease nor one of its attempts.
func (p *abeeDailySourcePacer) waitResume(ctx context.Context) error {
	if p == nil {
		return ctx.Err()
	}
	p.mu.Lock()
	at := p.resume
	p.mu.Unlock()
	return sleepUntilAbeeDaily(ctx, at)
}

func sleepUntilAbeeDaily(ctx context.Context, at time.Time) error {
	d := time.Until(at)
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
