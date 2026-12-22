package logic

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

const acceptancePolicyKey = "weekly-v1"
const acceptanceLeaseTTL = 2 * time.Minute

// The timer and test bench persist identical intake rules. Only the test
// initiator is extra audit metadata; it cannot change qualification behavior.
func acceptanceBatchConfig(module config.ProductAcceptanceReviewConf, source productacceptance.SourceOptions, initiatedBy string) ([]byte, error) {
	return json.Marshal(struct {
		config.ProductAcceptanceReviewConf
		ReadBusinessFromNewTable bool
		RevalidateSources        bool
		WeeklyPool               bool
		AssetSources             []productacceptance.AssetSource
		TestInitiatedBy          string `json:"TestInitiatedBy,omitempty"`
	}{module, source.ReadBusinessFromNewTable, false, true, source.AssetSources, initiatedBy})
}

func acceptanceWorkerConfiguration(c *config.Config) (config.ProductAcceptanceReviewConf, string, string, error) {
	snapshot, err := c.ProductAcceptanceReview.Snapshot()
	if err != nil {
		return snapshot, "", "", err
	}
	if snapshot.InitialWeekStart == "" {
		return snapshot, "", "", fmt.Errorf("product acceptance initial Monday must be configured before scheduling")
	}
	if len(snapshot.SpaceIDs) == 0 {
		return snapshot, "", "", fmt.Errorf("请配置 ProductAcceptanceReview.SpaceIDs，至少指定一个空间")
	}
	link := larknotify.RequirementBoardURL(c, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	parsed, err := url.Parse(link)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return snapshot, "", "", fmt.Errorf("product acceptance source requirement URL is not configured")
	}
	fingerprint, err := snapshot.Fingerprint()
	key := fmt.Sprintf("%s/%t", snapshot.InitialWeekStart, c.ReadsRequirementBusinessFromNewTable())
	return snapshot, key, fingerprint + "/" + key, err
}

// A failed renewal cancels all remaining work. Database fences still protect
// each transaction if a blocked dependency ignores context cancellation.
func runAcceptanceWithLease(ctx context.Context, interval time.Duration, renew func(context.Context) error, work func(context.Context) error) error {
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopped := make(chan struct{})
	renewalError := make(chan error, 1)
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-workCtx.Done():
				return
			case <-ticker.C:
				if err := renew(workCtx); err != nil {
					if workCtx.Err() == nil {
						renewalError <- err
						cancel()
					}
					return
				}
			}
		}
	}()
	err := work(workCtx)
	cancel()
	<-stopped
	select {
	case renewErr := <-renewalError:
		return errors.Join(err, renewErr)
	default:
		return err
	}
}

// Start the future-only coordinator so live config can enable scheduling.
// Historical batches are resumed only through explicit management actions.
func StartProductAcceptanceWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || s.DefaultDB == nil {
		return
	}
	go runProductAcceptanceWorker(ctx, s)
}
func runProductAcceptanceWorker(ctx context.Context, s *svc.ServiceContext) {
	runProductAcceptanceWorkerWithClock(ctx, s, time.Now)
}

// Only the scheduling wall clock is injectable. Timer/polling mechanics and
// database lease clocks keep their production behavior.
func runProductAcceptanceWorkerWithClock(ctx context.Context, s *svc.ServiceContext, wallNow func() time.Time) {
	store := productacceptance.NewStore(s.DefaultDB)
	environment := config.NormalizeUploadEnvSegment(s.Config.Mode)
	owner := "acceptance/" + uuid.NewString()
	var controller productacceptance.ScheduleController
	var timer *time.Timer
	var timerC <-chan time.Time
	var token productacceptance.SchedulePlan
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	busy := make(chan struct{}, 1)
	lastWarning := ""
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()

	recordFailure := func(scheduled time.Time, reason string) {
		logx.WithContext(ctx).Errorf("product acceptance schedule failure: scheduled_at=%s reason=%s; no historical catch-up", scheduled.Format(time.RFC3339), reason)
		reportAcceptanceScheduleFailure(ctx, s, store, environment, scheduled, reason)
	}
	configure := func() (productacceptance.ScheduleSettings, config.ProductAcceptanceReviewConf, productacceptance.SourceOptions) {
		current := s.ConfPtr()
		module, _, fingerprint, err := acceptanceWorkerConfiguration(current)
		sourceOptions := acceptanceSourceOptions(current, module)
		if !current.ProductAcceptanceReview.Enabled {
			return productacceptance.ScheduleSettings{Enabled: false}, module, sourceOptions
		}
		if err != nil {
			if lastWarning != err.Error() {
				logx.WithContext(ctx).Errorf("product acceptance schedule not ready: %v", err)
				lastWarning = err.Error()
			}
			return productacceptance.ScheduleSettings{Enabled: true, Ready: false}, module, sourceOptions
		}
		lastWarning = ""
		return productacceptance.ScheduleSettings{Enabled: true, Ready: true, Schedule: module.Schedule, Fingerprint: fingerprint, InitialWeekStart: module.InitialWeekStart}, module, sourceOptions
	}
	arm := func(settings productacceptance.ScheduleSettings) {
		plan, err := controller.Observe(wallNow().UTC(), settings)
		if err != nil {
			logx.WithContext(ctx).Errorf("product acceptance schedule: %v", err)
			return
		}
		if plan == token {
			return
		}
		if timer != nil {
			timer.Stop()
		}
		timerC = nil
		token = plan
		if !plan.At.IsZero() {
			timer = time.NewTimer(plan.At.Sub(wallNow()))
			timerC = timer.C
		}
	}
	settings, _, _ := configure()
	arm(settings)
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			settings, _, _ := configure()
			arm(settings)
		case <-timerC:
			fired := token
			latest, module, sourceOptions := configure()
			scheduled, ok, err := controller.Fire(fired, wallNow().UTC(), latest)
			if err != nil {
				logx.WithContext(ctx).Errorf("product acceptance timer validation: %v", err)
				if errors.Is(err, productacceptance.ErrMissedSchedule) {
					recordFailure(fired.At, "timer_late")
				}

			}
			if ok {
				select {
				case busy <- struct{}{}:
					// Establish in this event handler before running asynchronous generation;
					// the caller's module is the complete latest validated config snapshot.
					var seedBytes [8]byte
					_, err := cryptorand.Read(seedBytes[:])
					if err == nil {
						raw, encodeErr := acceptanceBatchConfig(module, sourceOptions, "")
						err = encodeErr
						if err == nil {
							run, created, createErr := store.EstablishPreparedRun(ctx, productacceptance.EstablishRunInput{Environment: environment, PolicyKey: acceptancePolicyKey, InitialWeekStart: module.InitialWeekStart, ScheduledAt: scheduled, ConfigSnapshot: raw, Seed: int64(binary.LittleEndian.Uint64(seedBytes[:]))}, owner, acceptanceLeaseTTL, func() error {
								freshModule, _, fingerprint, err := acceptanceWorkerConfiguration(s.ConfPtr())
								if err != nil {
									return err
								}
								if !freshModule.Enabled || fingerprint != latest.Fingerprint {
									return fmt.Errorf("product acceptance configuration changed before batch commit")
								}
								return nil
							})
							err = createErr
							if err == nil {
								if created {
									go func() { defer func() { <-busy }(); processAcceptanceRun(ctx, s, store, run.ID, owner) }()
								} else {
									// Another replica or an earlier trigger already established
									// this occurrence. Never turn a timer into historical recovery.
									<-busy
								}
							}
						}
					}
					if err != nil {
						<-busy
						logx.WithContext(ctx).Errorf("product acceptance occurrence was not established: %v", err)
						recordFailure(fired.At, "establishment_failed")
					}
				default:
					logx.WithContext(ctx).Errorf("product acceptance occurrence was not established because worker is busy; manual handling required")
					recordFailure(fired.At, "worker_busy")
				}
			}
			// The timer channel was consumed even if the wall clock moved back
			// and Fire rejected an early observation. Re-arm the current plan.
			token = productacceptance.SchedulePlan{}
			arm(latest)
		}
	}
}
func processAcceptanceRun(ctx context.Context, s *svc.ServiceContext, store *productacceptance.Store, id, owner string) {
	run, err := store.AcquireRunLease(ctx, id, owner, acceptanceLeaseTTL)
	if errors.Is(err, productacceptance.ErrLeaseLost) {
		return
	}
	if err != nil {
		logx.WithContext(ctx).Errorf("product acceptance acquire lease: %v", err)
		return
	}
	_, err = resumeAcceptanceRun(ctx, s, store, run, owner)
	if err != nil {
		logx.WithContext(ctx).Errorf("product acceptance resume run %s: %v", id, err)
	}
}
