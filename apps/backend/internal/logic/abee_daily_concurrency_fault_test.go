package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"sync/atomic"
	"testing"
	"time"
)

func TestDailyConcurrencyHungGroupsReleaseForFollowingWindows(t *testing.T) {
	for _, concurrency := range []int{10, 20, 30} {
		for _, hung := range []int{1, 5, concurrency} {
			t.Run(fmt.Sprintf("c%d-hung%d", concurrency, hung), func(t *testing.T) {
				start := time.Now().Add(-time.Hour)
				jobs := make([]repo.AbeeDailySummaryJob, 0, concurrency*2)
				for i := 0; i < concurrency; i++ {
					for w := 0; w < 2; w++ {
						jobs = append(jobs, repo.AbeeDailySummaryJob{ID: fmt.Sprintf("%d/%d", i, w), ChatID: fmt.Sprintf("oc_%d", i), Environment: "test", AppID: "app", RunKind: "daily", WindowStart: start.Add(time.Duration(w) * time.Minute), WindowEnd: start.Add(time.Duration(w+1) * time.Minute), AttemptCount: 1})
					}
				}
				var retried, healthy atomic.Int32
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				runAbeeDailyClaimedBatchLimited(ctx, jobs, concurrency, func(ctx context.Context, j repo.AbeeDailySummaryJob) {
					var group, window int
					fmt.Sscanf(j.ID, "%d/%d", &group, &window)
					if group >= hung || window == 1 {
						healthy.Add(1)
						return
					}
					state := &dailyProcessorJobsFake{}
					p := &abeeDailySummaryProcessor{jobs: state, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: 15 * time.Millisecond}
					p.processClaimed(ctx, j)
					if state.finishStatus == "RETRYABLE" && state.finishCode == "PROCESSING_ERROR" {
						retried.Add(1)
					}
				})
				if ctx.Err() != nil || int(retried.Load()) != hung || int(healthy.Load()) != 2*concurrency-hung {
					t.Fatalf("workers not released: retry=%d healthy=%d ctx=%v", retried.Load(), healthy.Load(), ctx.Err())
				}
			})
		}
	}
}

func TestDailyGroupTimeoutConfigBounds(t *testing.T) {
	for _, s := range []int{0, 1, 600, 3600} {
		if d, e := abeeDailyGroupTimeout(s); e != nil || d <= 0 {
			t.Fatalf("valid %d: %v", s, e)
		}
	}
	for _, s := range []int{-1, 3601} {
		if _, e := abeeDailyGroupTimeout(s); e == nil {
			t.Fatalf("invalid %d accepted", s)
		}
	}
}
