package logic

import (
	"context"
	"fmt"
	"time"
)

func dailyEnrichmentBudget(seconds int) (time.Duration, error) {
	if seconds == 0 {
		seconds = 60
	}
	if seconds < 1 || seconds > 120 {
		return 0, fmt.Errorf("daily enrichment budget must be 1..120 seconds")
	}
	return time.Duration(seconds) * time.Second, nil
}

// Optional object discovery/verification may degrade to unverified, but must
// leave time for independently grounded business conclusions and final audit.
// Parent cancellation still cancels the entire attempt.
func dailyEnrichmentContext(parent context.Context, seconds int) (context.Context, context.CancelFunc, error) {
	budget, err := dailyEnrichmentBudget(seconds)
	if err != nil {
		return nil, nil, err
	}
	if deadline, ok := parent.Deadline(); ok {
		remaining := time.Until(deadline) / 5
		if remaining < budget {
			budget = remaining
		}
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	return ctx, cancel, nil
}

func dailyAuthorEnrichmentContext(parent context.Context, remainingAuthors int) (context.Context, context.CancelFunc) {
	deadline, ok := parent.Deadline()
	if !ok || remainingAuthors < 1 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, time.Until(deadline)/time.Duration(remainingAuthors))
}
