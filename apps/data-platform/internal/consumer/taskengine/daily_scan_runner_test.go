package taskengineconsumer

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	taskengine "gateai_aicp/apps/data-platform/internal/service/taskengine"
)

type blockingDailyScanner struct {
	started  chan taskengine.DailyScannerConfig
	finished chan error
	release  chan struct{}
}

func newBlockingDailyScanner() *blockingDailyScanner {
	return &blockingDailyScanner{
		started:  make(chan taskengine.DailyScannerConfig, 4),
		finished: make(chan error, 4),
		release:  make(chan struct{}),
	}
}

func (s *blockingDailyScanner) run(ctx context.Context, cfg taskengine.DailyScannerConfig) (bool, error) {
	s.started <- cfg
	select {
	case <-s.release:
		s.finished <- nil
		return true, nil
	case <-ctx.Done():
		s.finished <- ctx.Err()
		return true, ctx.Err()
	}
}

func (s *blockingDailyScanner) RunDailyScan(ctx context.Context, cfg taskengine.DailyScannerConfig) (bool, error) {
	return s.run(ctx, cfg)
}

func (s *blockingDailyScanner) RunCronDailyScan(ctx context.Context, cfg taskengine.DailyScannerConfig) (bool, error) {
	return s.run(ctx, cfg)
}

func (s *blockingDailyScanner) RunDailyScanNow(ctx context.Context, cfg taskengine.DailyScannerConfig) (bool, error) {
	return s.run(ctx, cfg)
}

type fakeScanLocker struct {
	mu               sync.Mutex
	held             bool
	acquireErr       error
	acquireDurations []time.Duration
	renewErr         error
	renewals         int
	releases         int
}

type fakeScanLease struct{ locker *fakeScanLocker }

func (l *fakeScanLocker) TryAcquire(_ context.Context, leaseDuration time.Duration) (scanlock.Lease, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.acquireDurations = append(l.acquireDurations, leaseDuration)
	if l.acquireErr != nil {
		return nil, false, l.acquireErr
	}
	if l.held {
		return nil, false, nil
	}
	l.held = true
	return &fakeScanLease{locker: l}, true, nil
}

func (l *fakeScanLease) Renew(context.Context, time.Duration) error {
	l.locker.mu.Lock()
	defer l.locker.mu.Unlock()
	l.locker.renewals++
	return l.locker.renewErr
}

func (l *fakeScanLease) Release(context.Context) error {
	l.locker.mu.Lock()
	defer l.locker.mu.Unlock()
	l.locker.held = false
	l.locker.releases++
	return nil
}

func TestDailyScanRunnerStartsAsynchronouslyRenewsAndRejectsConcurrentTrigger(t *testing.T) {
	scanner := newBlockingDailyScanner()
	locker := &fakeScanLocker{}
	runner := newDailyScanRunner(testDailyScanSchedule("2s", "200ms", "20ms"), scanner, locker)
	var logs bytes.Buffer
	runner.logger = log.New(&logs, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.Start(ctx)

	type triggerResult struct {
		accepted bool
		err      error
	}
	triggered := make(chan triggerResult, 1)
	go func() {
		accepted, err := runner.TriggerManual(context.Background())
		triggered <- triggerResult{accepted: accepted, err: err}
	}()
	select {
	case result := <-triggered:
		if result.err != nil || !result.accepted {
			t.Fatalf("accepted=%t err=%v", result.accepted, result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("trigger waited for the scan worker instead of returning asynchronously")
	}
	var scanConfig taskengine.DailyScannerConfig
	select {
	case scanConfig = <-scanner.started:
	case <-time.After(time.Second):
		t.Fatal("asynchronous scan worker did not start")
	}
	if scanConfig.TriggerSource != "manual" || scanConfig.WorkerID == "" {
		t.Fatalf("scan config=%+v", scanConfig)
	}
	if accepted, err := runner.TriggerManual(context.Background()); err != nil || accepted {
		t.Fatalf("concurrent accepted=%t err=%v", accepted, err)
	}
	eventually(t, time.Second, func() bool {
		locker.mu.Lock()
		defer locker.mu.Unlock()
		return locker.renewals > 0
	})
	close(scanner.release)
	select {
	case err := <-scanner.finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("scan worker did not finish")
	}
	eventually(t, time.Second, func() bool {
		locker.mu.Lock()
		defer locker.mu.Unlock()
		return locker.releases == 1
	})
	if err := runner.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	locker.mu.Lock()
	defer locker.mu.Unlock()
	if locker.releases != 1 || locker.held || len(locker.acquireDurations) != 2 || locker.acquireDurations[0] != 200*time.Millisecond {
		t.Fatalf("releases=%d held=%t acquire_durations=%v", locker.releases, locker.held, locker.acquireDurations)
	}
	for _, marker := range []string{"trigger accepted", `source="manual"`, "worker_id=", "lock_key=", "worker started", "worker finished", `outcome="completed"`, "renewals="} {
		if !strings.Contains(logs.String(), marker) {
			t.Fatalf("logs missing %q: %s", marker, logs.String())
		}
	}
}

func TestDailyScanRunnerFailsClosedWhenRedisIsUnavailable(t *testing.T) {
	scanner := newBlockingDailyScanner()
	cause := errors.New("redis unavailable")
	runner := newDailyScanRunner(testDailyScanSchedule("2s", "200ms", "20ms"), scanner, &fakeScanLocker{acquireErr: cause})
	runner.Start(context.Background())
	accepted, err := runner.TriggerManual(context.Background())
	if accepted || !errors.Is(err, cause) {
		t.Fatalf("accepted=%t err=%v", accepted, err)
	}
	select {
	case <-scanner.started:
		t.Fatal("scan worker started without Redis lock")
	default:
	}
	if err := runner.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDailyScanRunnerCancelsAtExecutionTimeout(t *testing.T) {
	scanner := newBlockingDailyScanner()
	locker := &fakeScanLocker{}
	runner := newDailyScanRunner(testDailyScanSchedule("50ms", "200ms", "20ms"), scanner, locker)
	runner.Start(context.Background())
	accepted, err := runner.TriggerManual(context.Background())
	if err != nil || !accepted {
		t.Fatalf("accepted=%t err=%v", accepted, err)
	}
	select {
	case err := <-scanner.finished:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("scan error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("scan worker did not stop at execution timeout")
	}
	if err := runner.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDailyScanRunnerCancelsWhenRedisRenewalFails(t *testing.T) {
	scanner := newBlockingDailyScanner()
	locker := &fakeScanLocker{renewErr: errors.New("redis unavailable")}
	runner := newDailyScanRunner(testDailyScanSchedule("2s", "200ms", "20ms"), scanner, locker)
	runner.Start(context.Background())
	accepted, err := runner.TriggerManual(context.Background())
	if err != nil || !accepted {
		t.Fatalf("accepted=%t err=%v", accepted, err)
	}
	select {
	case err := <-scanner.finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("scan error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("scan worker continued after losing Redis lock")
	}
	if err := runner.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func testDailyScanSchedule(timeout, lease, renewal string) config.TaskEngineScheduleConfig {
	return config.TaskEngineScheduleConfig{
		Timezone: "Asia/Shanghai", Hour: 8, PageSize: 100,
		ExecutionTimeout: timeout, LockKey: "task-engine:test:daily-scan",
		LockLeaseDuration: lease, LockRenewInterval: renewal,
	}
}

func eventually(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition was not met before timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
