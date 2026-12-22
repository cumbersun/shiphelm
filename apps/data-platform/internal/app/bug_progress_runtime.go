package app

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	bugconsumer "gateai_aicp/apps/data-platform/internal/consumer/bugprogress"
	postgresconnection "gateai_aicp/apps/data-platform/internal/database/postgres/connection"
	bugstore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/bugprogress"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/platform/redisconnection"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	bugservice "gateai_aicp/apps/data-platform/internal/service/bugprogress"
)

func buildBugProgressRuntime(ctx context.Context, cfg config.Config, deps *Dependencies) (*bugservice.Service, *bugconsumer.Module, error) {
	if deps.TaskEngineRedis == nil {
		client, err := redisconnection.New(cfg.Platform.Redis)
		if err != nil {
			return nil, nil, err
		}
		deps.TaskEngineRedis = client
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err := deps.TaskEngineRedis.Ping(pingCtx).Err()
	cancel()
	if err != nil {
		return nil, nil, fmt.Errorf("Bug scan Redis unavailable: %w", err)
	}
	locker, err := scanlock.NewRedis(deps.TaskEngineRedis, cfg.Modules.BugProgress.ScanLockKey)
	if err != nil {
		return nil, nil, err
	}
	if deps.Postgres == nil {
		client, err := postgresconnection.Connect(ctx, cfg.Platform.Postgres)
		if err != nil {
			return nil, nil, err
		}
		deps.Postgres = client
	}
	store, err := bugstore.NewStore(deps.Postgres.DB())
	if err != nil {
		return nil, nil, err
	}
	settings := cfg.Modules.BugProgress
	client, err := newBugProgressBackendClient(cfg)
	if err != nil {
		return nil, nil, err
	}
	service, err := bugservice.New(store, client, deps.Metrics)
	if err != nil {
		return nil, nil, err
	}
	var streams []messagequeue.Stream
	var producer messagequeue.Producer
	if settings.Consumer.Enabled {
		for i := 0; i < settings.Workers.Concurrency; i++ {
			stream, err := messagequeue.NewKafkaStream(messagequeue.KafkaStreamConfig{Brokers: cfg.Platform.Kafka.Brokers, Topic: settings.Consumer.Topic, GroupID: settings.Consumer.Group})
			if err != nil {
				closeTaskEngineMessaging(streams, producer)
				return nil, nil, err
			}
			streams = append(streams, stream)
		}
		producer, err = messagequeue.NewKafkaProducer(cfg.Platform.Kafka.Brokers, settings.Consumer.DLQTopic)
		if err != nil {
			closeTaskEngineMessaging(streams, producer)
			return nil, nil, err
		}
	}
	consumer, err := bugconsumer.New(settings, service, streams, producer, locker, deps.Metrics)
	if err != nil {
		closeTaskEngineMessaging(streams, producer)
		return nil, nil, err
	}
	return service, consumer, nil
}

func newBugProgressBackendClient(cfg config.Config) (*backendclient.TaskProgressClient, error) {
	settings := cfg.Modules.TaskEngine.Backend
	timeout, err := time.ParseDuration(settings.Timeout)
	if err != nil {
		return nil, err
	}
	return backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: settings.BaseURL, Timeout: timeout, Headers: settings.Headers})
}
