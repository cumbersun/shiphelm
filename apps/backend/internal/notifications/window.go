package notifications

import (
	"context"
	"time"
)

const (
	Retention          = 60 * 24 * time.Hour
	IndicatorRetention = 15 * 24 * time.Hour
)

type windowKey struct{}

// Pin one cutoff for all sources in a request. This is a read window, not a
// deletion policy; old roots can still establish eligibility for new replies.
func WithWindow(ctx context.Context) context.Context {
	if _, ok := ctx.Value(windowKey{}).(time.Time); ok {
		return ctx
	}
	return WithWindowStart(ctx, time.Now().UTC().Add(-Retention))
}
func WithWindowStart(ctx context.Context, start time.Time) context.Context {
	return context.WithValue(ctx, windowKey{}, start.UTC().Truncate(time.Millisecond))
}

func IndicatorWindowStart(ctx context.Context) time.Time {
	return WindowStart(ctx).Add(Retention - IndicatorRetention)
}

func WindowStart(ctx context.Context) time.Time {
	if at, ok := ctx.Value(windowKey{}).(time.Time); ok {
		return at
	}
	return time.Now().UTC().Add(-Retention).Truncate(time.Millisecond)
}
