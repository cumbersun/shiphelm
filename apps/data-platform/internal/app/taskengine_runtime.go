package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gateai_aicp/apps/data-platform/internal/app/module"
	"gateai_aicp/apps/data-platform/internal/config"
	postgresconnection "gateai_aicp/apps/data-platform/internal/database/postgres/connection"
	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	"gateai_aicp/apps/data-platform/internal/platform/aipermits"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	openaiadapter "gateai_aicp/apps/data-platform/internal/platform/openai"
	"gateai_aicp/apps/data-platform/internal/platform/redisconnection"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	taskengineservice "gateai_aicp/apps/data-platform/internal/service/taskengine"
)

func buildTaskEngineRuntime(ctx context.Context, cfg config.Config, dependencies *Dependencies) (module.TaskEngine, error) {
	if dependencies == nil {
		return module.TaskEngine{}, errors.New("TaskEngine runtime dependencies are required")
	}
	if dependencies.TaskEngineRedis == nil {
		client, err := redisconnection.New(cfg.Platform.Redis)
		if err != nil {
			return module.TaskEngine{}, err
		}
		dependencies.TaskEngineRedis = client
	}
	pingCtx, pingCancel := context.WithTimeout(ctx, 3*time.Second)
	err := dependencies.TaskEngineRedis.Ping(pingCtx).Err()
	pingCancel()
	if err != nil {
		return module.TaskEngine{}, fmt.Errorf("TaskEngine Redis unavailable for AI permits and daily scan lock: %w", err)
	}
	permits, err := aipermits.New(dependencies.TaskEngineRedis, cfg.Modules.TaskEngine.AIConcurrency.RedisKey, cfg.Modules.TaskEngine.AIConcurrency.Limit)
	if err != nil {
		return module.TaskEngine{}, err
	}
	dailyScanLock, err := scanlock.NewRedis(dependencies.TaskEngineRedis, cfg.Modules.TaskEngine.Schedule.LockKey)
	if err != nil {
		return module.TaskEngine{}, err
	}
	log.Printf("TaskEngine AI concurrency: limit=%d redisKey=%q task_timeout=100s permit_lease=110s renewal=false; daily schedule timezone=%q hour=%d minute=%d execution_timeout=%s lock_key=%q lock_lease=%s lock_renew_interval=%s", cfg.Modules.TaskEngine.AIConcurrency.Limit, cfg.Modules.TaskEngine.AIConcurrency.RedisKey, cfg.Modules.TaskEngine.Schedule.Timezone, cfg.Modules.TaskEngine.Schedule.Hour, cfg.Modules.TaskEngine.Schedule.Minute, cfg.Modules.TaskEngine.Schedule.ExecutionTimeout, cfg.Modules.TaskEngine.Schedule.LockKey, cfg.Modules.TaskEngine.Schedule.LockLeaseDuration, cfg.Modules.TaskEngine.Schedule.LockRenewInterval)
	if dependencies.Postgres == nil {
		postgresClient, err := postgresconnection.Connect(ctx, cfg.Platform.Postgres)
		if err != nil {
			return module.TaskEngine{}, err
		}
		dependencies.Postgres = postgresClient
	}
	cooldown, _ := time.ParseDuration(cfg.Modules.TaskEngine.AICooldown)
	store, err := taskenginestore.NewStore(dependencies.Postgres.DB(), cooldown)
	if err != nil {
		return module.TaskEngine{}, err
	}
	backendTimeout, _ := time.ParseDuration(cfg.Modules.TaskEngine.Backend.Timeout)
	backend, err := backendclient.NewTaskProgressClient(backendclient.Config{
		BaseURL: cfg.Modules.TaskEngine.Backend.BaseURL, Timeout: backendTimeout, Headers: cfg.Modules.TaskEngine.Backend.Headers,
	})
	if err != nil {
		return module.TaskEngine{}, err
	}
	openAITimeout, _ := time.ParseDuration(cfg.Modules.TaskEngine.OpenAI.Timeout)
	openAI, err := openaiadapter.NewClient(openaiadapter.Config{
		APIKey: cfg.Modules.TaskEngine.OpenAI.APIKey, BaseURL: cfg.Modules.TaskEngine.OpenAI.BaseURL,
		Model: cfg.Modules.TaskEngine.OpenAI.Model, Timeout: openAITimeout,
		MaxOutputTokens: cfg.Modules.TaskEngine.OpenAI.MaxOutputTokens, Headers: cfg.Modules.TaskEngine.OpenAI.Headers,
		ResponseFormat: cfg.Modules.TaskEngine.OpenAI.ResponseFormat, UseResponsesAPI: cfg.Modules.TaskEngine.OpenAI.UseResponseAPI,
	})
	if err != nil {
		return module.TaskEngine{}, err
	}
	service, err := taskengineservice.NewService(taskengineservice.Options{
		AIPermits: permits,
		Store:     store, Backend: backend, OpenAI: openAI, OpenAIModel: cfg.Modules.TaskEngine.OpenAI.Model,
		OpenAIEndpoint: openAIEndpoint(cfg.Modules.TaskEngine.OpenAI.BaseURL, cfg.Modules.TaskEngine.OpenAI.UseResponseAPI), RuleVersion: "task-progress-rules.v1",
		LeaseDuration: 2 * time.Minute, MaxAttempts: 8,
	})
	if err != nil {
		return module.TaskEngine{}, err
	}
	streams := make([]messagequeue.Stream, 0)
	var producer messagequeue.Producer
	if cfg.Modules.TaskEngine.Consumer.Enabled {
		for index := 0; index < cfg.Modules.TaskEngine.Workers.Concurrency; index++ {
			stream, err := messagequeue.NewKafkaStream(messagequeue.KafkaStreamConfig{
				Brokers: cfg.Platform.Kafka.Brokers, Topic: cfg.Modules.TaskEngine.Consumer.Topic,
				GroupID: cfg.Modules.TaskEngine.Consumer.Group,
			})
			if err != nil {
				closeTaskEngineMessaging(streams, producer)
				return module.TaskEngine{}, fmt.Errorf("create TaskEngine Kafka stream %d: %w", index, err)
			}
			streams = append(streams, stream)
		}
		producer, err = messagequeue.NewKafkaProducer(cfg.Platform.Kafka.Brokers, cfg.Modules.TaskEngine.Consumer.DLQTopic)
		if err != nil {
			closeTaskEngineMessaging(streams, producer)
			return module.TaskEngine{}, fmt.Errorf("create TaskEngine DLQ producer: %w", err)
		}
	}
	return module.BuildTaskEngine(cfg.Modules.TaskEngine, service, streams, producer, dailyScanLock)
}

func closeTaskEngineMessaging(streams []messagequeue.Stream, producer messagequeue.Producer) {
	for _, stream := range streams {
		_ = stream.Close()
	}
	if producer != nil {
		_ = producer.Close()
	}
}

func openAIEndpoint(baseURL string, useResponsesAPI bool) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	if useResponsesAPI {
		return baseURL + "/responses"
	}
	return baseURL + "/chat/completions"
}
