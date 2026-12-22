package larknotify

import (
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

const defaultCollaborationRetryMaxAttempts = 3

var defaultCollaborationRetryIntervals = []time.Duration{
	time.Minute,
	5 * time.Minute,
	30 * time.Minute,
}

func CollaborationRetryPolicy(cfg config.LarkNotifyConf) (int, []time.Duration) {
	maxAttempts := cfg.CollaborationRetryMaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultCollaborationRetryMaxAttempts
	}
	if len(cfg.CollaborationRetryIntervals) == 0 {
		out := make([]time.Duration, len(defaultCollaborationRetryIntervals))
		copy(out, defaultCollaborationRetryIntervals)
		return maxAttempts, out
	}
	intervals := make([]time.Duration, 0, len(cfg.CollaborationRetryIntervals))
	for _, raw := range cfg.CollaborationRetryIntervals {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			continue
		}
		intervals = append(intervals, d)
	}
	if len(intervals) == 0 {
		out := make([]time.Duration, len(defaultCollaborationRetryIntervals))
		copy(out, defaultCollaborationRetryIntervals)
		return maxAttempts, out
	}
	return maxAttempts, intervals
}
