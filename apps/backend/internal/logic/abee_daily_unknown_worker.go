package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	"strings"
	"sync"
	"time"
)

type dailyUnknownBatchResult struct {
	Scanned, Confirmed, Unresolved int
	Next                           string
}

func dailyUnknownWorkerSettings(env string, c config.LarkAbeeConf) (repo.AbeeDailyUnknownScanScope, time.Time, int, error) {
	var empty repo.AbeeDailyUnknownScanScope
	if !c.DailySummaryUnknownReconcileEnabled || strings.TrimSpace(c.AppID) == "" || c.AppID != strings.TrimSpace(c.AppID) {
		return empty, time.Time{}, 0, fmt.Errorf("daily unknown reconciliation requires explicit app opt-in")
	}
	start, end, stop, err := validateAbeeDailyRecurringStatus(env, c)
	if err != nil {
		return empty, time.Time{}, 0, err
	}
	concurrency, err := abeeDailyFormalConcurrency(c.DailySummaryConcurrency)
	if err != nil {
		return empty, time.Time{}, 0, err
	}
	return repo.AbeeDailyUnknownScanScope{Environment: env, AppID: c.AppID, Campaign: c.DailySummaryDebugRunID, Start: start, End: end}, stop, concurrency, nil
}

// This worker has no message sender. It may only confirm a frozen intent from
// one complete, exact remote receipt. Missing/failed/ambiguous reads stay UNKNOWN.
// A separate lease and bounded pool keep reconciliation off generation slots.
func StartAbeeDailyUnknownReconcileWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || !s.Config.LarkAbee.DailySummaryUnknownReconcileEnabled {
		return
	}
	scope, deadline, concurrency, err := dailyUnknownWorkerSettings(webhookEnvironment(s), s.Config.LarkAbee)
	if err != nil || s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() {
		logx.Errorf("[abee-daily-unknown] disabled: invalid test campaign, database or reader")
		return
	}
	if !time.Now().Before(deadline) {
		return
	}
	store := repo.NewAbeeDailyUnknownReceiptRepository(s.DefaultDB)
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "unknown-" + abeeDailyLeaseNameForApp(scope.Environment, scope.AppID)}
	go func() {
		runCtx, stop := context.WithDeadline(ctx, deadline)
		defer stop()
		runLarkAbeeWithLease(runCtx, lease, newLarkAbeeHolderID(), func(owned context.Context) error {
			return runDailyUnknownLoop(owned, store, s.LarkAbeeOpenAPIClient, scope, concurrency, abeeDailyWorkerTick, 15*time.Second, func(r dailyUnknownBatchResult, err error) {
				if owned.Err() != nil {
					return
				}
				if err != nil {
					// Do not include remote response bodies or credentials in logs.
					logx.Errorf("[abee-daily-unknown] scan unavailable; cursor retained")
				} else if r.Scanned > 0 {
					logx.Infof("[abee-daily-unknown] scanned=%d confirmed=%d unresolved=%d", r.Scanned, r.Confirmed, r.Unresolved)
				}
			})
		}, func(format string, args ...any) { logx.Infof(format, args...) })
	}()
}

func runDailyUnknownLoop(ctx context.Context, store repo.AbeeDailyUnknownReceiptScanner, reader abeeDailyReceiptHistory, scope repo.AbeeDailyUnknownScanScope, concurrency int, interval, timeout time.Duration, report func(dailyUnknownBatchResult, error)) error {
	if interval <= 0 {
		return fmt.Errorf("daily unknown interval must be positive")
	}
	cursor := ""
	for ctx.Err() == nil {
		r, err := runDailyUnknownBatch(ctx, store, reader, scope, cursor, 100, concurrency, timeout)
		if err == nil {
			cursor = r.Next
		}
		if report != nil {
			report(r, err)
		}
		if !sleepOrDone(ctx, interval) {
			break
		}
	}
	return ctx.Err()
}

func runDailyUnknownBatch(ctx context.Context, store repo.AbeeDailyUnknownReceiptScanner, reader abeeDailyReceiptHistory, scope repo.AbeeDailyUnknownScanScope, after string, limit, concurrency int, timeout time.Duration) (dailyUnknownBatchResult, error) {
	out := dailyUnknownBatchResult{Next: after}
	if store == nil || reader == nil || scope.Environment != "test" || strings.TrimSpace(scope.AppID) == "" || strings.TrimSpace(scope.Campaign) == "" || scope.Start.IsZero() || !scope.Start.Before(scope.End) || scope.End.Sub(scope.Start) > 120*time.Hour || limit < 1 || limit > 100 || concurrency < 1 || concurrency > 32 || timeout <= 0 || timeout > 30*time.Second {
		return out, fmt.Errorf("invalid bounded daily unknown batch")
	}
	scanCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	rows, err := store.ListUnknownCandidates(scanCtx, scope, after, limit)
	stop()
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		return out, fmt.Errorf("daily unknown scanner exceeded requested page")
	}
	previous := after
	for _, row := range rows {
		if row.JobID <= previous || strings.TrimSpace(row.ChatID) == "" {
			return out, fmt.Errorf("daily unknown scanner returned invalid cursor or identity")
		}
		previous = row.JobID
	}
	if len(rows) == 0 {
		out.Next = ""
		return out, ctx.Err()
	}
	jobs := make(chan repo.AbeeDailyUnknownCandidate, len(rows))
	for _, row := range rows {
		jobs <- row
	}
	close(jobs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < concurrency && i < len(rows); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for row := range jobs {
				if ctx.Err() != nil {
					return
				}
				confirmed := reconcileDailyUnknownCandidate(ctx, store, reader, scope, row, timeout)
				mu.Lock()
				out.Scanned++
				if confirmed {
					out.Confirmed++
				} else {
					out.Unresolved++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	// Advance over failed rows too; they remain durable UNKNOWN and are visited
	// again after the cursor wraps. A permanently bad first page cannot starve
	// the next page. SENT receipts are excluded by the repository query.
	out.Next = previous
	return out, nil
}

func reconcileDailyUnknownCandidate(ctx context.Context, store repo.AbeeDailyUnknownReceiptRepository, reader abeeDailyReceiptHistory, scope repo.AbeeDailyUnknownScanScope, row repo.AbeeDailyUnknownCandidate, timeout time.Duration) (confirmed bool) {
	defer func() {
		if recover() != nil {
			confirmed = false
		}
	}()
	itemCtx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	id, err := ReconcileAbeeDailyUnknown(itemCtx, store, reader, row.JobID, scope.Environment, scope.AppID, row.ChatID)
	return err == nil && id != ""
}
