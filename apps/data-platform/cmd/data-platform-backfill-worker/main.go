package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gateai_aicp/apps/data-platform/internal/app/backfillworker"
	"gateai_aicp/apps/data-platform/internal/config"
	mongoconnection "gateai_aicp/apps/data-platform/internal/database/mongodb/connection"
	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
)

func main() {
	configPath := flag.String("f", "etc/data-platform-local.yaml", "config file path")
	workerID := flag.String("worker-id", "", "stable worker identity; defaults to HOSTNAME")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if !cfg.Server.BackfillJobs.Enabled || !cfg.Modules.Context.Features.HistoricalWorker {
		log.Fatal("backfill jobs and Context historicalWorker must be enabled")
	}
	id := strings.TrimSpace(*workerID)
	if id == "" {
		id = strings.TrimSpace(os.Getenv("HOSTNAME"))
	}
	if id == "" {
		id = fmt.Sprintf("worker-%d", os.Getpid())
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	mongoClient, err := mongoconnection.Connect(ctx, cfg.Platform.Mongo)
	if err != nil {
		log.Fatalf("initialize backfill worker MongoDB: %v", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := mongoClient.Close(closeCtx); err != nil {
			log.Printf("close backfill worker MongoDB: %v", err)
		}
	}()
	repository, err := contextrepo.NewBackfillJobRepository(mongoClient.Database(), cfg.Server.BackfillJobs.Collection)
	if err != nil {
		log.Fatal(err)
	}
	if err := repository.EnsureIndexes(ctx); err != nil {
		log.Fatal(err)
	}
	worker, err := backfillworker.New(cfg, repository, mongoClient.Database(), id)
	if err != nil {
		log.Fatal(err)
	}
	if err := worker.Run(ctx); err != nil {
		log.Fatalf("run backfill worker: %v", err)
	}
}
