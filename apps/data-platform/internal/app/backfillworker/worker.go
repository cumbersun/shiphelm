package backfillworker

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	dataapp "gateai_aicp/apps/data-platform/internal/app"
	"gateai_aicp/apps/data-platform/internal/config"
	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/backfill"
	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"

	"go.mongodb.org/mongo-driver/mongo"
)

type Store interface {
	Claim(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration) (backfilljob.Job, error)
	Heartbeat(ctx context.Context, id, workerID string, now time.Time, leaseDuration time.Duration, progress backfilljob.Progress) error
	Complete(ctx context.Context, id, workerID string, now time.Time, progress backfilljob.Progress) error
	Fail(ctx context.Context, id, workerID string, now time.Time, progress backfilljob.Progress, cause string) error
	Release(ctx context.Context, id, workerID string, now time.Time, progress backfilljob.Progress) error
}

type Worker struct {
	config            config.Config
	store             Store
	database          *mongo.Database
	workerID          string
	pollInterval      time.Duration
	leaseDuration     time.Duration
	heartbeatInterval time.Duration
	executeJob        func(context.Context, backfilljob.Job, func(backfilljob.Progress)) error
}

func New(cfg config.Config, store Store, database *mongo.Database, workerID string) (*Worker, error) {
	if store == nil || database == nil {
		return nil, fmt.Errorf("backfill job store and MongoDB database are required")
	}
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return nil, fmt.Errorf("backfill worker ID is required")
	}
	pollInterval, err := time.ParseDuration(cfg.Server.BackfillJobs.PollInterval)
	if err != nil {
		return nil, err
	}
	leaseDuration, err := time.ParseDuration(cfg.Server.BackfillJobs.LeaseDuration)
	if err != nil {
		return nil, err
	}
	heartbeatInterval, err := time.ParseDuration(cfg.Server.BackfillJobs.HeartbeatInterval)
	if err != nil {
		return nil, err
	}
	worker := &Worker{
		config: cfg, store: store, database: database, workerID: workerID,
		pollInterval: pollInterval, leaseDuration: leaseDuration, heartbeatInterval: heartbeatInterval,
	}
	worker.executeJob = worker.execute
	return worker, nil
}

func (w *Worker) Run(ctx context.Context) error {
	log.Printf("backfill worker started: worker_id=%q poll_interval=%s lease_duration=%s", w.workerID, w.pollInterval, w.leaseDuration)
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		job, err := w.store.Claim(claimCtx, w.workerID, time.Now(), w.leaseDuration)
		cancel()
		if errors.Is(err, contextrepo.ErrNoBackfillJobAvailable) {
			if err := waitFor(ctx, w.pollInterval); err != nil {
				return nil
			}
			continue
		}
		if err != nil {
			log.Printf("backfill worker claim failed: worker_id=%q error=%v", w.workerID, err)
			if err := waitFor(ctx, w.pollInterval); err != nil {
				return nil
			}
			continue
		}
		log.Printf("backfill job claimed: job_id=%q type=%q attempt=%d worker_id=%q dry_run=%t", job.ID, job.Type, job.Attempts, w.workerID, job.Options.DryRun)
		if err := w.runJob(ctx, job); err != nil && ctx.Err() == nil {
			log.Printf("backfill job finalization failed: job_id=%q error=%v", job.ID, err)
		}
	}
}

func (w *Worker) runJob(parent context.Context, job backfilljob.Job) error {
	jobCtx, cancelJob := context.WithCancel(parent)
	defer cancelJob()
	state := &progressState{value: job.Progress}
	heartbeatCtx, stopHeartbeat := context.WithCancel(context.Background())
	heartbeatDone := make(chan error, 1)
	go func() {
		heartbeatDone <- w.heartbeat(heartbeatCtx, cancelJob, job.ID, state)
	}()

	runErr := w.executeJob(jobCtx, job, func(progress backfilljob.Progress) {
		state.Set(progress)
		logProgress(job.ID, progress)
	})
	stopHeartbeat()
	heartbeatErr := <-heartbeatDone
	progress := state.Get()
	if heartbeatErr != nil {
		runErr = errors.Join(runErr, heartbeatErr)
	}

	finalizeCtx, cancelFinalize := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelFinalize()
	if parent.Err() != nil {
		log.Printf("backfill job interrupted; returning to queue: job_id=%q task_after=%q requirement_asset_after=%q state_after=%q",
			job.ID, progress.TaskAfterID, progress.RequirementAssetAfterID, progress.StateAfterID)
		return w.store.Release(finalizeCtx, job.ID, w.workerID, time.Now(), progress)
	}
	if runErr != nil {
		message := compactError(runErr)
		log.Printf("backfill job failed: job_id=%q error=%q", job.ID, message)
		return w.store.Fail(finalizeCtx, job.ID, w.workerID, time.Now(), progress, message)
	}
	log.Printf("backfill job succeeded: job_id=%q discovered=%d processed=%d updated=%d failed=%d",
		job.ID, progress.Discovered, progress.Processed, progress.Updated, progress.Failed)
	return w.store.Complete(finalizeCtx, job.ID, w.workerID, time.Now(), progress)
}

func (w *Worker) heartbeat(ctx context.Context, cancelJob context.CancelFunc, jobID string, state *progressState) error {
	ticker := time.NewTicker(w.heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			heartbeatCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := w.store.Heartbeat(heartbeatCtx, jobID, w.workerID, time.Now(), w.leaseDuration, state.Get())
			cancel()
			if err != nil {
				cancelJob()
				return fmt.Errorf("persist backfill heartbeat: %w", err)
			}
		}
	}
}

func (w *Worker) execute(ctx context.Context, job backfilljob.Job, update func(backfilljob.Progress)) error {
	switch job.Type {
	case backfilljob.TypeS3History, backfilljob.TypeS3Reconcile:
		return w.executeFileJob(ctx, job, update)
	case backfilljob.TypeMongoContextSearch:
		return w.executeMongoJob(ctx, job, update)
	default:
		return fmt.Errorf("unsupported backfill job type %q", job.Type)
	}
}

func (w *Worker) executeFileJob(ctx context.Context, job backfilljob.Job, update func(backfilljob.Progress)) error {
	runtime, err := dataapp.NewContextFileRuntime(ctx, w.config)
	if err != nil {
		return fmt.Errorf("initialize Context file runtime: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := runtime.Close(closeCtx); err != nil {
			log.Printf("close Context file runtime: job_id=%q error=%v", job.ID, err)
		}
	}()
	runner, err := backfill.NewFileRunner(runtime, runtime.Store, runtime.Pipeline)
	if err != nil {
		return err
	}
	options := backfill.FileOptions{
		NamespaceID: w.config.Modules.Context.NamespaceID,
		Source:      job.Options.Source, BatchSize: job.Options.BatchSize, Concurrency: job.Options.Concurrency,
		RatePerSecond: job.Options.RatePerSecond, MaxItems: job.Options.MaxItems, DryRun: job.Options.DryRun,
		TaskAfterID:               resumeCursor(job.Progress.TaskAfterID, job.Options.TaskAfterID),
		RequirementAssetAfterID:   resumeCursor(job.Progress.RequirementAssetAfterID, job.Options.RequirementAssetAfterID),
		ActivityAttachmentAfterID: resumeCursor(job.Progress.ActivityAttachmentAfterID, job.Options.ActivityAttachmentAfterID),
		StateAfterID:              resumeCursor(job.Progress.StateAfterID, job.Options.StateAfterID),
		OnProgress: func(stats backfill.FileStats) error {
			update(fileProgress(stats))
			return nil
		},
	}
	var stats backfill.FileStats
	if job.Type == backfilljob.TypeS3History {
		stats, err = runner.RunHistory(ctx, options)
	} else {
		stats, err = runner.Reconcile(ctx, options)
	}
	update(fileProgress(stats))
	return err
}

func (w *Worker) executeMongoJob(ctx context.Context, job backfilljob.Job, update func(backfilljob.Progress)) error {
	if job.Options.EnsureIndexes && !job.Options.DryRun {
		if err := contextrepo.EnsureOriginalCollectionIndexes(ctx, w.database); err != nil {
			return fmt.Errorf("ensure MongoDB Context indexes: %w", err)
		}
	}
	repository, err := contextrepo.NewBackfillRepository(w.database)
	if err != nil {
		return err
	}
	runner, err := backfill.NewMongoRunner(repository)
	if err != nil {
		return err
	}
	stats, err := runner.Run(ctx, backfill.MongoOptions{
		Collection: job.Options.Collection, BatchSize: job.Options.BatchSize, DryRun: job.Options.DryRun,
		OnProgress: func(stats backfill.MongoStats) error {
			update(mongoProgress(stats))
			return nil
		},
	})
	update(mongoProgress(stats))
	return err
}

type progressState struct {
	mu    sync.RWMutex
	value backfilljob.Progress
}

func (s *progressState) Set(value backfilljob.Progress) {
	s.mu.Lock()
	s.value = value
	s.mu.Unlock()
}

func (s *progressState) Get() backfilljob.Progress {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.value
}

func fileProgress(stats backfill.FileStats) backfilljob.Progress {
	progress := backfilljob.Progress{
		Phase: "running", Discovered: stats.Discovered, Processed: stats.Processed,
		Created: stats.Created, Updated: stats.Updated, Deleted: stats.Deleted,
		Unchanged: stats.Unchanged, Unsupported: stats.Unsupported, Stale: stats.Stale, Failed: stats.Failed,
		TaskAfterID: stats.LastIDs["task_artifact"], RequirementAssetAfterID: stats.LastIDs["requirement_asset"],
		ActivityAttachmentAfterID: stats.LastIDs["activity_attachment"],
		StateAfterID:              stats.StateLastID,
	}
	start := len(stats.Failures) - 20
	if start < 0 {
		start = 0
	}
	for _, failure := range stats.Failures[start:] {
		progress.RecentFailures = append(progress.RecentFailures, backfilljob.Failure{
			Source: string(failure.SourceType), ID: failure.SourceID, Error: failure.Error,
		})
	}
	return progress
}

func mongoProgress(stats backfill.MongoStats) backfilljob.Progress {
	progress := backfilljob.Progress{
		Phase: "running", Discovered: stats.Scanned, Processed: stats.Updated,
		Updated: stats.Updated, WouldUpdate: stats.WouldUpdate, Stale: stats.Stale, Failed: stats.Failed,
	}
	start := len(stats.Failures) - 20
	if start < 0 {
		start = 0
	}
	for _, failure := range stats.Failures[start:] {
		progress.RecentFailures = append(progress.RecentFailures, backfilljob.Failure{
			Source: string(failure.Source), ID: failure.ID, Error: failure.Error,
		})
	}
	return progress
}

func resumeCursor(progress, configured string) string {
	if strings.TrimSpace(progress) != "" {
		return strings.TrimSpace(progress)
	}
	return strings.TrimSpace(configured)
}

func logProgress(jobID string, progress backfilljob.Progress) {
	log.Printf("backfill job progress: job_id=%q discovered=%d processed=%d created=%d updated=%d unchanged=%d failed=%d task_after=%q requirement_asset_after=%q state_after=%q",
		jobID, progress.Discovered, progress.Processed, progress.Created, progress.Updated,
		progress.Unchanged, progress.Failed, progress.TaskAfterID, progress.RequirementAssetAfterID, progress.StateAfterID)
}

func compactError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	const maximum = 2048
	if len(message) > maximum {
		message = message[:maximum]
	}
	return message
}

func waitFor(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
