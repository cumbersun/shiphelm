package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateai_aicp/apps/data-platform/internal/app"
	"gateai_aicp/apps/data-platform/internal/config"
	mongoconnection "gateai_aicp/apps/data-platform/internal/database/mongodb/connection"
	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/backfill"
)

func main() {
	configPath := flag.String("f", "etc/data-platform-local.yaml", "config file path")
	job := flag.String("job", "mongo-context-search", "backfill job")
	collection := flag.String("collection", "all", "topic_documents, topic_artifacts, or all")
	batchSize := flag.Int("batch-size", 200, "MongoDB keyset batch size")
	dryRun := flag.Bool("dry-run", false, "scan and tokenize without updating MongoDB")
	ensureIndexes := flag.Bool("ensure-indexes", true, "ensure Context search indexes before backfill")
	fileSource := flag.String("source", "all", "task_artifact, requirement_asset, or all")
	concurrency := flag.Int("concurrency", 2, "S3 file processing concurrency")
	ratePerSecond := flag.Int("rate", 0, "maximum S3 files started per second; 0 is unlimited")
	maxItems := flag.Int("max-items", 0, "maximum S3 bindings to inspect; 0 is unlimited")
	afterID := flag.String("after-id", "", "resume PostgreSQL source scan after this business ID")
	taskAfterID := flag.String("task-after-id", "", "resume task_artifact scan after this business ID")
	requirementAssetAfterID := flag.String("requirement-asset-after-id", "", "resume requirement_asset scan after this business ID")
	stateAfterID := flag.String("state-after-id", "", "resume MongoDB reconcile scan after this parse document ID")
	interval := flag.Duration("interval", 0, "repeat s3-reconcile at this interval; 0 runs once")
	flag.Parse()

	if *job != "mongo-context-search" && *job != "s3-history" && *job != "s3-reconcile" {
		log.Fatalf("unsupported backfill job %q", *job)
	}
	if *interval < 0 || (*interval > 0 && *job != "s3-reconcile") {
		log.Fatalf("interval is only supported for s3-reconcile and cannot be negative")
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if *job == "mongo-context-search" {
		if err := runMongoBackfill(ctx, cfg, *collection, *batchSize, *dryRun, *ensureIndexes); err != nil {
			log.Fatalf("run MongoDB backfill: %v", err)
		}
		return
	}
	options := backfill.FileOptions{
		NamespaceID: cfg.Modules.Context.NamespaceID, Source: *fileSource, BatchSize: *batchSize,
		Concurrency: *concurrency, RatePerSecond: *ratePerSecond, MaxItems: *maxItems,
		DryRun: *dryRun, AfterID: *afterID, TaskAfterID: *taskAfterID,
		RequirementAssetAfterID: *requirementAssetAfterID, StateAfterID: *stateAfterID,
	}
	if err := runFileJob(ctx, cfg, *job, options, *interval); err != nil {
		log.Fatalf("run %s: %v", *job, err)
	}
}

func runMongoBackfill(ctx context.Context, cfg config.Config, collection string, batchSize int, dryRun, ensureIndexes bool) error {
	client, err := mongoconnection.Connect(ctx, cfg.Platform.Mongo)
	if err != nil {
		return fmt.Errorf("initialize MongoDB: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.Close(closeCtx); err != nil {
			log.Printf("close MongoDB: %v", err)
		}
	}()

	if ensureIndexes && !dryRun {
		if err := contextrepo.EnsureOriginalCollectionIndexes(ctx, client.Database()); err != nil {
			return fmt.Errorf("ensure MongoDB Context indexes: %w", err)
		}
	}
	repository, err := contextrepo.NewBackfillRepository(client.Database())
	if err != nil {
		return fmt.Errorf("initialize MongoDB backfill repository: %w", err)
	}
	runner, err := backfill.NewMongoRunner(repository)
	if err != nil {
		return fmt.Errorf("initialize MongoDB backfill: %w", err)
	}
	stats, err := runner.Run(ctx, backfill.MongoOptions{Collection: collection, BatchSize: batchSize, DryRun: dryRun})
	for _, failure := range stats.Failures {
		_, _ = fmt.Fprintf(os.Stderr, "mongo_backfill_failure source=%q id=%q error=%q\n", failure.Source, failure.ID, failure.Error)
	}
	for _, item := range stats.StaleItems {
		_, _ = fmt.Fprintf(os.Stderr, "mongo_backfill_stale source=%q id=%q\n", item.Source, item.ID)
	}
	_, _ = fmt.Fprintf(os.Stdout, "mongo_context_backfill scanned=%d would_update=%d updated=%d stale=%d failed=%d dry_run=%t\n",
		stats.Scanned, stats.WouldUpdate, stats.Updated, stats.Stale, stats.Failed, dryRun)
	return err
}

func runFileJob(ctx context.Context, cfg config.Config, job string, options backfill.FileOptions, interval time.Duration) error {
	runtime, err := app.NewContextFileRuntime(ctx, cfg)
	if err != nil {
		return fmt.Errorf("initialize Context file runtime: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := runtime.Close(closeCtx); err != nil {
			log.Printf("close Context file runtime: %v", err)
		}
	}()
	runner, err := backfill.NewFileRunner(runtime, runtime.Store, runtime.Pipeline)
	if err != nil {
		return fmt.Errorf("initialize S3 file runner: %w", err)
	}
	for {
		var stats backfill.FileStats
		if job == "s3-history" {
			stats, err = runner.RunHistory(ctx, options)
		} else {
			stats, err = runner.Reconcile(ctx, options)
		}
		printFileStats(job, stats, options.DryRun)
		printFileFailures(stats.Failures)
		if err != nil {
			if interval <= 0 {
				return err
			}
			log.Printf("%s run incomplete: %v", job, err)
		}
		if interval <= 0 {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func printFileFailures(failures []backfill.FileFailure) {
	for _, failure := range failures {
		_, _ = fmt.Fprintf(os.Stderr, "file_failure source=%q id=%q error=%q\n", failure.SourceType, failure.SourceID, failure.Error)
	}
}

func printFileStats(job string, stats backfill.FileStats, dryRun bool) {
	_, _ = fmt.Fprintf(os.Stdout,
		"%s discovered=%d processed=%d created=%d updated=%d deleted=%d unchanged=%d unsupported=%d stale=%d failed=%d dry_run=%t task_after=%q requirement_asset_after=%q state_after=%q\n",
		job, stats.Discovered, stats.Processed, stats.Created, stats.Updated, stats.Deleted, stats.Unchanged,
		stats.Unsupported, stats.Stale, stats.Failed, dryRun, stats.LastIDs["task_artifact"],
		stats.LastIDs["requirement_asset"], stats.StateLastID)
}
