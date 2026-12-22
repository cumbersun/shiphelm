package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateai_aicp/apps/event-consumer/internal/backfill"
	"gateai_aicp/apps/event-consumer/internal/builder"
	_ "gateai_aicp/apps/event-consumer/internal/builder/auto" // auto-register builders
	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/consumer"
	"gateai_aicp/apps/event-consumer/internal/db"
	"gateai_aicp/apps/event-consumer/internal/dispatcher"
	"gateai_aicp/apps/event-consumer/internal/monitor"
	"gateai_aicp/apps/event-consumer/internal/reconcile"
	"gateai_aicp/apps/event-consumer/internal/retry"
	"gateai_aicp/apps/event-consumer/internal/topology"
)

func main() {
	configPath := flag.String("f", "etc/event-consumer-local.yaml", "config file path")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	log.Printf("starting event-consumer (env=%s)", cfg.Worker.Env)

	// Load topology.
	t, err := topology.LoadFromDir(cfg.Topology.ResourceDir)
	if err != nil {
		log.Fatalf("load topology: %v", err)
	}
	log.Printf("loaded %d resources from topology", len(t.Resources))
	for resourceName, resource := range t.Resources {
		if resource.Payload.Builder != "" && builder.Get(resource.Payload.Builder) == nil {
			log.Fatalf("resource %s references unregistered builder %q", resourceName, resource.Payload.Builder)
		}
	}

	// Initialize DB.
	database, err := db.NewWithConfig(cfg.Database)
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	log.Println("database connected")

	// Initialize components.
	eventConsumer := consumer.New(database, t, cfg)
	dispatcher := dispatcher.New(database, cfg)
	retrier := retry.New(database, cfg.Worker.Env, eventConsumer)
	scanner := backfill.NewScanner(database, t, cfg, eventConsumer)
	backfillHandler := backfill.NewHandler(database, t, eventConsumer)
	permissionReconciler := reconcile.NewPermissionRunner(database, eventConsumer, cfg)
	monitorHandler := monitor.NewHandler(
		database,
		t,
		cfg.Worker.Env,
		cfg.Dispatcher.Enabled,
		cfg.Dispatcher.WebhookUrl,
	)

	// Register custom builders.
	_ = builder.Get // imported via auto package

	// Start components.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go eventConsumer.Run(ctx)
	if cfg.Dispatcher.Enabled {
		go dispatcher.Run(ctx)
	} else {
		log.Println("dispatcher disabled; events will remain in nexus_outbox")
	}
	go retrier.Run(ctx)
	go scanner.Run(ctx)
	if cfg.PermissionReconcile.Enabled {
		go permissionReconciler.Run(ctx)
	} else {
		log.Println("permission reconcile disabled")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", monitorHandler.Dashboard)
	mux.HandleFunc("/internal/v1/monitor/summary", monitorHandler.Summary)
	mux.HandleFunc("/internal/v1/backfill/reprocess", backfillHandler.Reprocess)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	readinessHandler := func(w http.ResponseWriter, r *http.Request) {
		readyCtx, readyCancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer readyCancel()
		if err := database.WithContext(readyCtx).Exec("SELECT 1").Error; err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready"))
	}
	mux.HandleFunc("/health", readinessHandler)
	mux.HandleFunc("/readyz", readinessHandler)
	server := &http.Server{Addr: cfg.Server.Addr, Handler: mux}
	go func() {
		log.Printf("internal API listening on %s", cfg.Server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("internal API stopped: %v", err)
			cancel()
		}
	}()

	// Wait for signal.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Println("shutting down")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = server.Shutdown(shutdownCtx)
}
