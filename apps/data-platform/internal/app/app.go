package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"gateai_aicp/apps/data-platform/internal/app/module"
	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/consumer"
	mongoconnection "gateai_aicp/apps/data-platform/internal/database/mongodb/connection"
	contextmongorepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	"gateai_aicp/apps/data-platform/internal/platform/health"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/platform/observability"
	"gateai_aicp/apps/data-platform/internal/service"
	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"
)

type App struct {
	config          config.Config
	dependencies    Dependencies
	consumers       *consumer.Manager
	services        *service.Registry
	server          *http.Server
	shutdownTimeout time.Duration
	mockKafka       *messagequeue.MockKafka
	manualConsumer  directContextConsumer
	consumerErrors  <-chan error
}

func New(cfg config.Config) (*App, error) {
	return NewWithContext(context.Background(), cfg)
}

func NewWithContext(ctx context.Context, cfg config.Config) (*App, error) {
	shutdownTimeout, err := cfg.Runtime.ShutdownDuration()
	if err != nil {
		return nil, err
	}
	metrics := observability.NewMetrics()
	app := &App{
		config:          cfg,
		dependencies:    Dependencies{Metrics: metrics},
		consumers:       consumer.NewManager(),
		services:        service.NewRegistry(),
		shutdownTimeout: shutdownTimeout,
	}
	if cfg.Modules.Context.Enabled {
		contextOptions := module.ContextOptions{}
		if cfg.Modules.Context.Consumer.Enabled {
			var mockKafka *messagequeue.MockKafka
			contextOptions, mockKafka, err = buildContextRuntime(ctx, cfg, &app.dependencies)
			if err != nil {
				_ = app.dependencies.Close(context.Background())
				return nil, fmt.Errorf("initialize Context runtime: %w", err)
			}
			app.mockKafka = mockKafka
		}
		contextModule, err := module.BuildContext(cfg.Modules.Context, contextOptions)
		if err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, fmt.Errorf("build Context module: %w", err)
		}
		if err := app.services.Register(contextModule.Service); err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		if err := app.consumers.Register(contextModule.Consumer); err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		app.consumerErrors = contextModule.Consumer.Errors()
		app.manualConsumer = contextModule.Consumer
		metrics.SetModuleReady("context", false)
	}
	var dailyScanTrigger manualDailyScanTrigger
	if cfg.Modules.TaskEngine.Enabled {
		taskEngineModule, err := buildTaskEngineRuntime(ctx, cfg, &app.dependencies)
		if err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, fmt.Errorf("initialize TaskEngine runtime: %w", err)
		}
		if err := app.services.Register(taskEngineModule.Service); err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		if err := app.consumers.Register(taskEngineModule.Consumer); err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		app.consumerErrors = mergeErrorChannels(app.consumerErrors, taskEngineModule.Consumer.Errors())
		dailyScanTrigger = taskEngineModule.Consumer
		metrics.SetModuleReady("task-engine", false)
	}
	if cfg.Modules.BugProgress.Enabled {
		bugService, bugConsumer, err := buildBugProgressRuntime(ctx, cfg, &app.dependencies)
		if err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, fmt.Errorf("initialize BugProgress runtime: %w", err)
		}
		if err := app.services.Register(bugService); err != nil {
			_ = bugConsumer.Stop(context.Background())
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		if err := app.consumers.Register(bugConsumer); err != nil {
			_ = bugConsumer.Stop(context.Background())
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		app.consumerErrors = mergeErrorChannels(app.consumerErrors, bugConsumer.Errors())
		metrics.SetModuleReady("bug-progress", false)
	}
	var backfillJobs *backfilljob.Service
	var fileFailures fileFailureStore
	if cfg.Server.BackfillJobs.Enabled {
		if app.dependencies.MongoDB == nil {
			mongoClient, err := mongoconnection.Connect(ctx, cfg.Platform.Mongo)
			if err != nil {
				_ = app.dependencies.Close(context.Background())
				return nil, fmt.Errorf("initialize backfill job MongoDB: %w", err)
			}
			app.dependencies.MongoDB = mongoClient
		}
		repository, err := contextmongorepo.NewBackfillJobRepository(app.dependencies.MongoDB.Database(), cfg.Server.BackfillJobs.Collection)
		if err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		if err := repository.EnsureIndexes(ctx); err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		backfillJobs, err = backfilljob.NewService(repository)
		if err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
		fileFailures, err = contextmongorepo.NewFileRepository(app.dependencies.MongoDB.Database())
		if err != nil {
			_ = app.dependencies.Close(context.Background())
			return nil, err
		}
	}
	mux := http.NewServeMux()
	if err := registerTaskEngineDailyScanHandler(mux, cfg, dailyScanTrigger); err != nil {
		_ = app.dependencies.Close(context.Background())
		return nil, err
	}
	if err := registerManualConsumerHandler(mux, cfg, app.manualConsumer); err != nil {
		_ = app.dependencies.Close(context.Background())
		return nil, err
	}
	if err := registerBackfillJobHandler(mux, cfg, backfillJobs); err != nil {
		_ = app.dependencies.Close(context.Background())
		return nil, err
	}
	if err := registerFileFailureHandler(mux, cfg, fileFailures); err != nil {
		_ = app.dependencies.Close(context.Background())
		return nil, err
	}
	health.Register(mux, app, cfg.Platform.Observability.MetricsPath, metrics.Handler())
	app.server = &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return app, nil
}

func (a *App) Ready(ctx context.Context) error {
	if err := a.services.Ready(ctx); err != nil {
		return err
	}
	if err := a.consumers.Ready(ctx); err != nil {
		return err
	}
	return nil
}

func (a *App) Run(ctx context.Context) error {
	if err := a.consumers.Start(ctx); err != nil {
		return errors.Join(err, a.dependencies.Close(context.Background()))
	}
	a.setModulesReady(true)
	serverErr := make(chan error, 1)
	go func() {
		log.Printf("data platform HTTP server listening on %s", a.server.Addr)
		if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
			return
		}
		serverErr <- nil
	}()

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-serverErr:
	case consumerErr := <-a.consumerErrors:
		if consumerErr != nil {
			runErr = fmt.Errorf("consumer runtime failed: %w", consumerErr)
		}
	}

	a.setModulesReady(false)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
	defer cancel()
	serverShutdownErr := a.server.Shutdown(shutdownCtx)
	consumerErr := a.consumers.Stop(shutdownCtx)
	dependencyErr := a.dependencies.Close(shutdownCtx)
	return errors.Join(runErr, serverShutdownErr, consumerErr, dependencyErr)
}

func (a *App) setModulesReady(ready bool) {
	if a.config.Modules.Context.Enabled {
		a.dependencies.Metrics.SetModuleReady("context", ready)
	}
	if a.config.Modules.TaskEngine.Enabled {
		a.dependencies.Metrics.SetModuleReady("task-engine", ready)
	}
	if a.config.Modules.BugProgress.Enabled {
		a.dependencies.Metrics.SetModuleReady("bug-progress", ready)
	}
}

func mergeErrorChannels(channels ...<-chan error) <-chan error {
	active := make([]<-chan error, 0, len(channels))
	for _, channel := range channels {
		if channel != nil {
			active = append(active, channel)
		}
	}
	if len(active) == 0 {
		return nil
	}
	if len(active) == 1 {
		return active[0]
	}
	merged := make(chan error, 1)
	for _, channel := range active {
		go func(source <-chan error) {
			if err, ok := <-source; ok && err != nil {
				select {
				case merged <- err:
				default:
				}
			}
		}(channel)
	}
	return merged
}

func (a *App) ConsumerNames() []string { return a.consumers.Names() }

func (a *App) PublishMockContext(ctx context.Context, data []byte) (messagequeue.MockReceipt, error) {
	if a == nil || a.mockKafka == nil {
		return messagequeue.MockReceipt{}, fmt.Errorf("mock Context Kafka is not enabled")
	}
	return a.mockKafka.Publish(ctx, data)
}
