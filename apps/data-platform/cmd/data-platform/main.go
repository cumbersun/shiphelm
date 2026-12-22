package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"
	"time"

	"gateai_aicp/apps/data-platform/internal/app"
	"gateai_aicp/apps/data-platform/internal/app/backfillworker"
	"gateai_aicp/apps/data-platform/internal/config"
	mongoconnection "gateai_aicp/apps/data-platform/internal/database/mongodb/connection"
	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
)

type runtimeComponent interface {
	Run(context.Context) error
}

type componentResult struct {
	name string
	err  error
}

func main() {
	configPath := flag.String("f", "etc/data-platform-local.yaml", "config file path")
	mockEventPath := flag.String("mock-event-file", "", "publish one JSON event to the in-memory mock Kafka consumer")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	logStartupConfiguration(cfg, *configPath)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	application, err := app.NewWithContext(ctx, cfg)
	if err != nil {
		log.Fatalf("initialize data platform: %v", err)
	}
	worker, workerMongo, err := newEmbeddedBackfillWorker(ctx, cfg)
	if err != nil {
		log.Fatalf("initialize embedded backfill worker: %v", err)
	}
	if *mockEventPath != "" {
		data, err := os.ReadFile(*mockEventPath)
		if err != nil {
			log.Fatalf("read mock Context event: %v", err)
		}
		receipt, err := application.PublishMockContext(ctx, data)
		if err != nil {
			log.Fatalf("publish mock Context event: %v", err)
		}
		go func() {
			result, err := receipt.Wait(ctx)
			if err != nil {
				log.Printf("mock Context event did not complete: %v", err)
				return
			}
			if result.Acked {
				log.Printf("mock Context event ACKed")
				return
			}
			log.Printf("mock Context event rejected: %v", result.Error)
		}()
	}
	log.Printf("starting Codrive Data Platform (env=%s)", cfg.Runtime.Env)
	runErr := runComponents(ctx, application, worker)
	var workerCloseErr error
	if workerMongo != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		workerCloseErr = workerMongo.Close(closeCtx)
		cancel()
	}
	if err := errors.Join(runErr, workerCloseErr); err != nil {
		log.Fatalf("data platform stopped with error: %v", err)
	}
	log.Println("data platform stopped")
}

func newEmbeddedBackfillWorker(ctx context.Context, cfg config.Config) (*backfillworker.Worker, *mongoconnection.Client, error) {
	if !cfg.Server.BackfillJobs.Enabled || !cfg.Modules.Context.Features.HistoricalWorker {
		return nil, nil, nil
	}
	mongoClient, err := mongoconnection.Connect(ctx, cfg.Platform.Mongo)
	if err != nil {
		return nil, nil, fmt.Errorf("connect MongoDB: %w", err)
	}
	closeOnError := func(cause error) (*backfillworker.Worker, *mongoconnection.Client, error) {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return nil, nil, errors.Join(cause, mongoClient.Close(closeCtx))
	}
	repository, err := contextrepo.NewBackfillJobRepository(mongoClient.Database(), cfg.Server.BackfillJobs.Collection)
	if err != nil {
		return closeOnError(err)
	}
	if err := repository.EnsureIndexes(ctx); err != nil {
		return closeOnError(err)
	}
	workerID := embeddedWorkerID()
	worker, err := backfillworker.New(cfg, repository, mongoClient.Database(), workerID)
	if err != nil {
		return closeOnError(err)
	}
	log.Printf("embedded backfill worker initialized: worker_id=%q", workerID)
	return worker, mongoClient, nil
}

func embeddedWorkerID() string {
	hostname := strings.TrimSpace(os.Getenv("HOSTNAME"))
	if hostname == "" {
		hostname, _ = os.Hostname()
		hostname = strings.TrimSpace(hostname)
	}
	if hostname == "" {
		hostname = fmt.Sprintf("pid-%d", os.Getpid())
	}
	return "api-" + hostname
}

func runComponents(ctx context.Context, api, worker runtimeComponent) error {
	if isNilRuntimeComponent(api) {
		return fmt.Errorf("data platform API component is required")
	}
	if isNilRuntimeComponent(worker) {
		return api.Run(ctx)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan componentResult, 2)
	go func() { results <- componentResult{name: "api", err: api.Run(runCtx)} }()
	go func() { results <- componentResult{name: "backfill worker", err: worker.Run(runCtx)} }()

	first := <-results
	parentStopped := ctx.Err() != nil
	cancel()
	second := <-results
	return errors.Join(componentRunError(first, parentStopped), componentRunError(second, true))
}

func isNilRuntimeComponent(component runtimeComponent) bool {
	if component == nil {
		return true
	}
	value := reflect.ValueOf(component)
	return value.Kind() == reflect.Ptr && value.IsNil()
}

func componentRunError(result componentResult, stopping bool) error {
	if result.err != nil {
		if stopping && errors.Is(result.err, context.Canceled) {
			return nil
		}
		return fmt.Errorf("%s stopped: %w", result.name, result.err)
	}
	if result.err == nil && !stopping {
		return fmt.Errorf("%s stopped unexpectedly", result.name)
	}
	return nil
}

func logStartupConfiguration(cfg config.Config, configPath string) {
	contextConfig := cfg.Modules.Context
	log.Printf("configuration loaded: file=%q env=%q addr=%q shutdown_timeout=%q",
		configPath, cfg.Runtime.Env, cfg.Server.Addr, cfg.Runtime.ShutdownTimeout)
	log.Printf("Context configuration: enabled=%t namespace=%q consumer_enabled=%t driver=%q file_workers=%d retry_workers=%d",
		contextConfig.Enabled, contextConfig.NamespaceID, contextConfig.Consumer.Enabled,
		contextConfig.Consumer.Driver, contextConfig.Workers.FileConcurrency, contextConfig.Workers.RetryConcurrency)
	log.Printf("infrastructure configuration: postgres_configured=%t mongo_enabled=%t mongo_database=%q object_storage_enabled=%t object_storage_region=%q kafka_enabled=%t kafka_brokers=%d ocr_enabled=%t",
		cfg.Platform.Postgres.SourceDSN != "", cfg.Platform.Mongo.Enabled, cfg.Platform.Mongo.Database,
		cfg.Platform.ObjectStorage.Enabled, cfg.Platform.ObjectStorage.Region, cfg.Platform.Kafka.Enabled,
		len(cfg.Platform.Kafka.Brokers), cfg.Platform.Parser.OCR.Enabled)
	if contextConfig.Consumer.Enabled {
		log.Printf("Context Kafka routes: file_topic=%q retry_topic=%q dlq_topic=%q file_group=%q retry_group=%q",
			contextConfig.Consumer.FileTopic, contextConfig.Consumer.FileRetryTopic,
			contextConfig.Consumer.DLQTopic, contextConfig.Consumer.FileGroup, contextConfig.Consumer.RetryGroup)
	}
	if cfg.Server.ManualConsume.Enabled {
		log.Printf("dev manual consumer endpoint enabled: method=POST path=%q auth=bearer max_body_bytes=%d timeout=%q main_kafka_read=bypassed",
			cfg.Server.ManualConsume.Path, cfg.Server.ManualConsume.MaxBodyBytes, cfg.Server.ManualConsume.Timeout)
	} else {
		log.Printf("dev manual consumer endpoint disabled")
	}
	log.Printf("backfill jobs: api_enabled=%t embedded_worker_enabled=%t",
		cfg.Server.BackfillJobs.Enabled,
		cfg.Server.BackfillJobs.Enabled && cfg.Modules.Context.Features.HistoricalWorker)
}
