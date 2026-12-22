package taskengineconsumer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	taskengine "gateai_aicp/apps/data-platform/internal/service/taskengine"
)

const dailyScanLockOperationTimeout = 3 * time.Second

var (
	errDailyScanRunnerNotStarted = errors.New("TaskEngine daily scan runner is not started")
	dailyScanWorkerSequence      atomic.Uint64
)

type dailyScanService interface {
	RunDailyScan(context.Context, taskengine.DailyScannerConfig) (bool, error)
	RunCronDailyScan(context.Context, taskengine.DailyScannerConfig) (bool, error)
	RunDailyScanNow(context.Context, taskengine.DailyScannerConfig) (bool, error)
}

// dailyScanRunner turns HTTP and cron triggers into background scan workers.
// Redis provides cross-replica mutual exclusion; PostgreSQL daily-run rows
// remain the durable pagination checkpoint used after timeout or process loss.
type dailyScanRunner struct {
	scanner       dailyScanService
	locker        scanlock.Provider
	config        taskengine.DailyScannerConfig
	lockKey       string
	timeout       time.Duration
	leaseDuration time.Duration
	renewInterval time.Duration
	logger        *log.Logger

	mu      sync.Mutex
	running bool
	runCtx  context.Context
	cancel  context.CancelFunc
	wait    sync.WaitGroup
}

func newDailyScanRunner(schedule config.TaskEngineScheduleConfig, scanner dailyScanService, locker scanlock.Provider) *dailyScanRunner {
	timeout, _ := time.ParseDuration(schedule.ExecutionTimeout)
	leaseDuration, _ := time.ParseDuration(schedule.LockLeaseDuration)
	renewInterval, _ := time.ParseDuration(schedule.LockRenewInterval)
	return &dailyScanRunner{
		scanner: scanner, locker: locker,
		config: taskengine.DailyScannerConfig{
			Timezone: schedule.Timezone,
			Hour:     schedule.Hour,
			Minute:   schedule.Minute,
			PageSize: schedule.PageSize,
		},
		lockKey: schedule.LockKey, timeout: timeout,
		leaseDuration: leaseDuration, renewInterval: renewInterval,
		logger: log.Default(),
	}
}

func (runner *dailyScanRunner) Start(ctx context.Context) {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.running {
		return
	}
	runner.runCtx, runner.cancel = context.WithCancel(ctx)
	runner.running = true
}

func (runner *dailyScanRunner) TriggerManual(ctx context.Context) (bool, error) {
	return runner.trigger(ctx, "manual", runner.scanner.RunDailyScanNow)
}

func (runner *dailyScanRunner) TriggerCron(ctx context.Context) (bool, error) {
	return runner.trigger(ctx, "cron", runner.scanner.RunCronDailyScan)
}

func (runner *dailyScanRunner) TriggerRecovery(ctx context.Context) (bool, error) {
	return runner.trigger(ctx, "recovery", runner.scanner.RunDailyScan)
}

func (runner *dailyScanRunner) trigger(
	ctx context.Context,
	source string,
	scan func(context.Context, taskengine.DailyScannerConfig) (bool, error),
) (bool, error) {
	runner.mu.Lock()
	running := runner.running
	runner.mu.Unlock()
	if !running {
		return false, errDailyScanRunnerNotStarted
	}

	lockCtx, lockCancel := context.WithTimeout(ctx, dailyScanLockOperationTimeout)
	lease, acquired, err := runner.locker.TryAcquire(lockCtx, runner.leaseDuration)
	lockCancel()
	if err != nil {
		runner.logger.Printf("TaskEngine daily scan trigger failed: source=%q lock_key=%q error=%v", source, runner.lockKey, err)
		return false, err
	}
	if !acquired {
		runner.logger.Printf("TaskEngine daily scan trigger skipped: source=%q lock_key=%q reason=redis_lock_held", source, runner.lockKey)
		return false, nil
	}

	workerID := newDailyScanWorkerID()
	runner.mu.Lock()
	if !runner.running {
		runner.mu.Unlock()
		runner.releaseLease(lease, source, workerID)
		return false, errDailyScanRunnerNotStarted
	}
	runCtx := runner.runCtx
	runner.wait.Add(1)
	runner.mu.Unlock()

	runner.logger.Printf("TaskEngine daily scan trigger accepted: source=%q worker_id=%q lock_key=%q", source, workerID, runner.lockKey)
	go func() {
		defer runner.wait.Done()
		runner.execute(runCtx, source, workerID, lease, scan)
	}()
	return true, nil
}

func (runner *dailyScanRunner) execute(
	parent context.Context,
	source, workerID string,
	lease scanlock.Lease,
	scan func(context.Context, taskengine.DailyScannerConfig) (bool, error),
) {
	startedAt := time.Now()
	scanCtx, scanCancel := context.WithTimeout(parent, runner.timeout)
	defer scanCancel()
	renewalErrors := make(chan error, 1)
	renewalDone := make(chan struct{})
	var renewals atomic.Int64
	go func() {
		defer close(renewalDone)
		ticker := time.NewTicker(runner.renewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-scanCtx.Done():
				return
			case <-ticker.C:
				renewCtx, renewCancel := context.WithTimeout(scanCtx, dailyScanLockOperationTimeout)
				err := lease.Renew(renewCtx, runner.leaseDuration)
				renewCancel()
				if err != nil {
					select {
					case renewalErrors <- err:
					default:
					}
					runner.logger.Printf("TaskEngine daily scan lock renewal failed: source=%q worker_id=%q lock_key=%q renewals=%d error=%v", source, workerID, runner.lockKey, renewals.Load(), err)
					scanCancel()
					return
				}
				renewals.Add(1)
			}
		}
	}()

	scanConfig := runner.config
	scanConfig.TriggerSource = source
	scanConfig.WorkerID = workerID
	runner.logger.Printf("TaskEngine daily scan worker started: source=%q worker_id=%q lock_key=%q execution_timeout=%s lock_lease=%s lock_renew_interval=%s page_size=%d", source, workerID, runner.lockKey, runner.timeout, runner.leaseDuration, runner.renewInterval, scanConfig.PageSize)
	ran, scanErr := scan(scanCtx, scanConfig)
	contextErr := scanCtx.Err()
	scanCancel()
	<-renewalDone
	var renewalErr error
	select {
	case renewalErr = <-renewalErrors:
	default:
	}
	runner.releaseLease(lease, source, workerID)

	outcome := "completed"
	if errors.Is(contextErr, context.DeadlineExceeded) {
		outcome = "timed_out"
	} else if renewalErr != nil {
		outcome = "lock_lost"
	} else if errors.Is(contextErr, context.Canceled) {
		outcome = "cancelled"
	} else if scanErr != nil {
		outcome = "failed"
	} else if !ran {
		outcome = "database_lease_not_acquired"
	}
	runner.logger.Printf("TaskEngine daily scan worker finished: source=%q worker_id=%q outcome=%q ran=%t renewals=%d duration=%s error=%v", source, workerID, outcome, ran, renewals.Load(), time.Since(startedAt).Round(time.Millisecond), scanErr)
}

func (runner *dailyScanRunner) Stop(ctx context.Context) error {
	runner.mu.Lock()
	if runner.running {
		runner.running = false
		if runner.cancel != nil {
			runner.cancel()
		}
	}
	runner.mu.Unlock()
	done := make(chan struct{})
	go func() {
		runner.wait.Wait()
		close(done)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return nil
	}
}

func newDailyScanWorkerID() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "unknown-host"
	}
	return fmt.Sprintf("%s-daily-scan-%d", hostname, dailyScanWorkerSequence.Add(1))
}

func (runner *dailyScanRunner) releaseLease(lease scanlock.Lease, source, workerID string) {
	releaseCtx, releaseCancel := context.WithTimeout(context.Background(), dailyScanLockOperationTimeout)
	defer releaseCancel()
	if err := lease.Release(releaseCtx); err != nil {
		runner.logger.Printf("TaskEngine daily scan lock release failed: source=%q worker_id=%q lock_key=%q error=%v", source, workerID, runner.lockKey, err)
	}
}
