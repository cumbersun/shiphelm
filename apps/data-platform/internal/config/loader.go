package config

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

func Load(path string) (Config, error) {
	cfg := DefaultConfig()
	if err := godotenv.Load(".env"); err != nil && !os.IsNotExist(err) {
		return cfg, fmt.Errorf("load data platform .env: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	expanded := []byte(os.ExpandEnv(string(data)))
	bootstrap, err := decodeNacosBootstrap(expanded)
	if err != nil {
		return cfg, fmt.Errorf("decode Nacos bootstrap: %w", err)
	}
	usingNacos := bootstrap != nil
	if usingNacos {
		if !isNacosEnabled() {
			return cfg, fmt.Errorf("Nacos bootstrap config requires NACOS_ENABLED=true")
		}
		expanded, err = fetchRemoteConfig(*bootstrap)
		if err != nil {
			return cfg, fmt.Errorf("load config from Nacos: %w", err)
		}
	}

	decoder := yaml.NewDecoder(bytes.NewReader(expanded))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		if usingNacos {
			return cfg, fmt.Errorf("decode Nacos DataId as YAML: %w", err)
		}
		return cfg, fmt.Errorf("decode local config: %w", err)
	}
	if err := applyEnvironmentOverrides(&cfg); err != nil {
		return cfg, err
	}
	if err := Validate(cfg); err != nil {
		if usingNacos {
			return cfg, fmt.Errorf("Nacos config invalid: %w", err)
		}
		return cfg, err
	}
	return cfg, nil
}

func applyEnvironmentOverrides(cfg *Config) error {
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_ADDR")); value != "" {
		cfg.Server.Addr = value
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_ENV")); value != "" {
		cfg.Runtime.Env = value
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_MANUAL_CONSUME_TOKEN"); ok {
		cfg.Server.ManualConsume.Token = strings.TrimSpace(value)
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_BACKFILL_JOBS_TOKEN"); ok {
		cfg.Server.BackfillJobs.Token = strings.TrimSpace(value)
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_SOURCE_POSTGRES_DSN")); value != "" {
		cfg.Platform.Postgres.SourceDSN = value
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_MONGO_ENABLED"); ok && strings.TrimSpace(value) != "" {
		enabled, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("DATA_PLATFORM_MONGO_ENABLED must be a boolean: %w", err)
		}
		cfg.Platform.Mongo.Enabled = enabled
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_MONGO_URI")); value != "" {
		cfg.Platform.Mongo.URI = value
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_MONGO_DATABASE")); value != "" {
		cfg.Platform.Mongo.Database = value
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_REDIS_ENABLED"); ok && strings.TrimSpace(value) != "" {
		enabled, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("DATA_PLATFORM_REDIS_ENABLED must be a boolean: %w", err)
		}
		cfg.Platform.Redis.Enabled = enabled
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_REDIS_ADDR")); value != "" {
		cfg.Platform.Redis.Addr = value
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_REDIS_TYPE")); value != "" {
		cfg.Platform.Redis.Type = value
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_REDIS_TLS")); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("DATA_PLATFORM_REDIS_TLS must be a boolean: %w", err)
		}
		cfg.Platform.Redis.TLS = enabled
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_REDIS_USERNAME"); ok {
		cfg.Platform.Redis.Username = strings.TrimSpace(value)
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_REDIS_PASSWORD"); ok {
		cfg.Platform.Redis.Password = value
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_REDIS_DB"); ok && strings.TrimSpace(value) != "" {
		database, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("DATA_PLATFORM_REDIS_DB must be an integer: %w", err)
		}
		cfg.Platform.Redis.DB = database
	}
	if value, ok := os.LookupEnv("DATA_PLATFORM_TASK_ENGINE_OPENAI_API_KEY"); ok {
		cfg.Modules.TaskEngine.OpenAI.APIKey = strings.TrimSpace(value)
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_TASK_ENGINE_OPENAI_BASE_URL")); value != "" {
		cfg.Modules.TaskEngine.OpenAI.BaseURL = value
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_TASK_ENGINE_OPENAI_MODEL")); value != "" {
		cfg.Modules.TaskEngine.OpenAI.Model = value
	}
	if value := strings.TrimSpace(os.Getenv("DATA_PLATFORM_TASK_ENGINE_BACKEND_BASE_URL")); value != "" {
		cfg.Modules.TaskEngine.Backend.BaseURL = value
	}
	return nil
}

func Validate(cfg Config) error {
	if cfg.Platform.Redis.Enabled {
		if err := cfg.Platform.Redis.Validate(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(cfg.Server.Addr) == "" {
		return fmt.Errorf("server.addr is required")
	}
	if strings.TrimSpace(cfg.Runtime.Env) == "" {
		return fmt.Errorf("runtime.env is required")
	}
	if cfg.Server.ManualConsume.Enabled {
		environment := strings.ToLower(strings.TrimSpace(cfg.Runtime.Env))
		switch environment {
		case "local", "dev", "development", "test", "testing":
		default:
			return fmt.Errorf("server.manualConsume can only be enabled in local, dev or test environments")
		}
		manualPath := strings.TrimSpace(cfg.Server.ManualConsume.Path)
		if manualPath == "" || manualPath == "/" || !strings.HasPrefix(manualPath, "/") {
			return fmt.Errorf("server.manualConsume.path must be an absolute HTTP path")
		}
		if manualPath == "/healthz" || manualPath == "/readyz" || manualPath == strings.TrimSpace(cfg.Platform.Observability.MetricsPath) {
			return fmt.Errorf("server.manualConsume.path conflicts with a platform endpoint")
		}
		if cfg.Server.ManualConsume.MaxBodyBytes <= 0 || cfg.Server.ManualConsume.MaxBodyBytes > 8*1024*1024 {
			return fmt.Errorf("server.manualConsume.maxBodyBytes must be between 1 byte and 8 MiB")
		}
		manualTimeout, err := time.ParseDuration(cfg.Server.ManualConsume.Timeout)
		if err != nil || manualTimeout <= 0 || manualTimeout > 10*time.Minute {
			return fmt.Errorf("server.manualConsume.timeout must be a positive duration no greater than 10 minutes")
		}
		if strings.TrimSpace(cfg.Server.ManualConsume.Token) == "" {
			return fmt.Errorf("server.manualConsume.token is required when manual consuming is enabled")
		}
		if !cfg.Modules.Context.Enabled || !cfg.Modules.Context.Consumer.Enabled || !cfg.Modules.Context.Features.FileConsumer {
			return fmt.Errorf("Context module and file consumer must be enabled for manual consuming")
		}
		if !strings.EqualFold(strings.TrimSpace(cfg.Modules.Context.Consumer.Driver), "kafka") || !cfg.Platform.Kafka.Enabled {
			return fmt.Errorf("real Kafka must be enabled so manual consumer failures can use Retry/DLQ")
		}
	}
	if cfg.Server.BackfillJobs.Enabled {
		jobs := cfg.Server.BackfillJobs
		jobPath := strings.TrimSpace(jobs.Path)
		if jobPath == "" || jobPath == "/" || !strings.HasPrefix(jobPath, "/") {
			return fmt.Errorf("server.backfillJobs.path must be an absolute HTTP path")
		}
		if jobPath == "/healthz" || jobPath == "/readyz" || jobPath == strings.TrimSpace(cfg.Platform.Observability.MetricsPath) || jobPath == strings.TrimSpace(cfg.Server.ManualConsume.Path) {
			return fmt.Errorf("server.backfillJobs.path conflicts with another endpoint")
		}
		if strings.TrimSpace(jobs.Token) == "" {
			return fmt.Errorf("server.backfillJobs.token is required when backfill jobs are enabled")
		}
		if strings.TrimSpace(jobs.Collection) == "" {
			return fmt.Errorf("server.backfillJobs.collection is required when backfill jobs are enabled")
		}
		pollInterval, err := time.ParseDuration(jobs.PollInterval)
		if err != nil || pollInterval <= 0 || pollInterval > time.Minute {
			return fmt.Errorf("server.backfillJobs.pollInterval must be a positive duration no greater than one minute")
		}
		leaseDuration, err := time.ParseDuration(jobs.LeaseDuration)
		if err != nil || leaseDuration < 30*time.Second {
			return fmt.Errorf("server.backfillJobs.leaseDuration must be at least 30 seconds")
		}
		heartbeatInterval, err := time.ParseDuration(jobs.HeartbeatInterval)
		if err != nil || heartbeatInterval <= 0 || heartbeatInterval >= leaseDuration/2 {
			return fmt.Errorf("server.backfillJobs.heartbeatInterval must be positive and less than half the lease duration")
		}
		if !cfg.Platform.Mongo.Enabled {
			return fmt.Errorf("platform.mongo must be enabled for persisted backfill jobs")
		}
		if !cfg.Modules.Context.Enabled || !cfg.Modules.Context.Features.HistoricalWorker {
			return fmt.Errorf("context module and historicalWorker feature must be enabled for backfill jobs")
		}
	}
	if _, err := cfg.Runtime.ShutdownDuration(); err != nil {
		return err
	}
	if cfg.Platform.Postgres.MaxOpenConns <= 0 || cfg.Platform.Postgres.MaxIdleConns < 0 {
		return fmt.Errorf("platform.postgres connection limits are invalid")
	}
	if _, err := time.ParseDuration(cfg.Platform.Postgres.ConnMaxLifetime); err != nil {
		return fmt.Errorf("platform.postgres.connMaxLifetime must be a Go duration: %w", err)
	}
	if cfg.Platform.Parser.MaxFileBytes <= 0 {
		return fmt.Errorf("platform.parser.maxFileBytes must be positive")
	}
	if duration, err := time.ParseDuration(cfg.Platform.Parser.Timeout); err != nil || duration <= 0 {
		return fmt.Errorf("platform.parser.timeout must be a positive Go duration")
	}
	if cfg.Platform.Parser.ChunkMaxRunes <= 0 || cfg.Platform.Parser.ChunkMaxLines <= 0 {
		return fmt.Errorf("platform.parser chunk limits must be positive")
	}
	if strings.TrimSpace(cfg.Platform.Parser.LegacyOffice.LibreOfficePath) == "" {
		return fmt.Errorf("platform.parser.legacyOffice.libreOfficePath is required")
	}
	if cfg.Platform.Parser.OCR.Enabled {
		ocr := cfg.Platform.Parser.OCR
		if strings.TrimSpace(ocr.TesseractPath) == "" || strings.TrimSpace(ocr.PDFToPPMPath) == "" ||
			strings.TrimSpace(ocr.RSVGConvertPath) == "" || strings.TrimSpace(ocr.AVIFDecPath) == "" || strings.TrimSpace(ocr.Languages) == "" {
			return fmt.Errorf("platform.parser.ocr commands and languages are required when OCR is enabled")
		}
		if ocr.PageSegMode < 0 || ocr.PageSegMode > 13 || ocr.MaxPages <= 0 || ocr.DPI <= 0 || ocr.MaxOutputBytes <= 0 {
			return fmt.Errorf("platform.parser.ocr limits are invalid")
		}
	}
	if strings.TrimSpace(cfg.Platform.Observability.MetricsPath) == "" {
		return fmt.Errorf("platform.observability.metricsPath is required")
	}
	if cfg.Platform.DefaultWorkers.Concurrency <= 0 || cfg.Platform.DefaultWorkers.QueueSize <= 0 {
		return fmt.Errorf("platform.defaultWorkers values must be positive")
	}
	if cfg.Platform.Kafka.Enabled {
		if len(cfg.Platform.Kafka.Brokers) == 0 {
			return fmt.Errorf("platform.kafka.brokers are required when Kafka is enabled")
		}
		for _, broker := range cfg.Platform.Kafka.Brokers {
			if strings.TrimSpace(broker) == "" {
				return fmt.Errorf("platform.kafka.brokers cannot contain an empty address")
			}
		}
	}
	if cfg.Platform.ObjectStorage.Enabled {
		if strings.TrimSpace(cfg.Platform.ObjectStorage.Region) == "" {
			return fmt.Errorf("platform.objectStorage.region is required when object storage is enabled")
		}
		hasAccessKey := strings.TrimSpace(cfg.Platform.ObjectStorage.AccessKey) != ""
		hasSecretKey := strings.TrimSpace(cfg.Platform.ObjectStorage.SecretKey) != ""
		if hasAccessKey != hasSecretKey {
			return fmt.Errorf("platform.objectStorage accessKey and secretKey must be configured together")
		}
	}
	if cfg.Modules.Context.Enabled {
		if strings.TrimSpace(cfg.Modules.Context.NamespaceID) == "" {
			return fmt.Errorf("modules.context.namespaceId is required when Context is enabled")
		}
		if cfg.Modules.Context.Consumer.RetryMax <= 0 {
			return fmt.Errorf("modules.context.consumer.retryMax must be positive")
		}
		retryBackoff, err := time.ParseDuration(cfg.Modules.Context.Consumer.RetryBackoff)
		if err != nil || retryBackoff <= 0 {
			return fmt.Errorf("modules.context.consumer.retryBackoff must be a positive Go duration")
		}
		retryBackoffMax, err := time.ParseDuration(cfg.Modules.Context.Consumer.RetryBackoffMax)
		if err != nil || retryBackoffMax <= 0 {
			return fmt.Errorf("modules.context.consumer.retryBackoffMax must be a positive Go duration")
		}
		if retryBackoffMax < retryBackoff {
			return fmt.Errorf("modules.context.consumer.retryBackoffMax cannot be less than retryBackoff")
		}
		if cfg.Modules.Context.Features.FileConsumer != cfg.Modules.Context.Consumer.Enabled {
			return fmt.Errorf("modules.context.features.fileConsumer and modules.context.consumer.enabled must be enabled or disabled together")
		}
		if cfg.Modules.Context.Consumer.Enabled {
			driver := strings.ToLower(strings.TrimSpace(cfg.Modules.Context.Consumer.Driver))
			if driver != "mock" && driver != "kafka" {
				return fmt.Errorf("modules.context.consumer.driver must be mock or kafka")
			}
			if driver == "kafka" && !cfg.Platform.Kafka.Enabled {
				return fmt.Errorf("platform.kafka.enabled must be true for the Kafka Context consumer")
			}
			if cfg.Modules.Context.Workers.FileConcurrency <= 0 {
				return fmt.Errorf("modules.context.workers.fileConcurrency must be positive when the consumer is enabled")
			}
			if driver == "kafka" {
				consumer := cfg.Modules.Context.Consumer
				if strings.TrimSpace(consumer.FileTopic) == "" || strings.TrimSpace(consumer.FileRetryTopic) == "" || strings.TrimSpace(consumer.DLQTopic) == "" {
					return fmt.Errorf("modules.context.consumer file, retry and DLQ topics are required for Kafka")
				}
				if strings.TrimSpace(consumer.FileGroup) == "" {
					return fmt.Errorf("modules.context.consumer.fileGroup is required for Kafka")
				}
				if cfg.Modules.Context.Workers.RetryConcurrency <= 0 {
					return fmt.Errorf("modules.context.workers.retryConcurrency must be positive for Kafka")
				}
			}
		}
	}
	if err := validateBugProgress(cfg); err != nil {
		return err
	}
	if cfg.Modules.TaskEngine.Enabled {
		taskEngine := cfg.Modules.TaskEngine
		if strings.TrimSpace(taskEngine.Backend.BaseURL) == "" {
			return fmt.Errorf("modules.taskEngine.backend.baseUrl is required when TaskEngine is enabled")
		}
		if headerValue(taskEngine.Backend.Headers, "X-Service-Token") == "" {
			return fmt.Errorf("modules.taskEngine.backend.headers.X-Service-Token is required when TaskEngine is enabled")
		}
		if timeout, err := time.ParseDuration(taskEngine.Backend.Timeout); err != nil || timeout <= 0 {
			return fmt.Errorf("modules.taskEngine.backend.timeout must be a positive Go duration")
		}
		if strings.TrimSpace(taskEngine.OpenAI.APIKey) == "" || strings.TrimSpace(taskEngine.OpenAI.Model) == "" {
			return fmt.Errorf("modules.taskEngine.openai.apiKey and model are required when TaskEngine is enabled")
		}
		if timeout, err := time.ParseDuration(taskEngine.OpenAI.Timeout); err != nil || timeout <= 0 {
			return fmt.Errorf("modules.taskEngine.openai.timeout must be a positive Go duration")
		}
		responseFormat := strings.ToLower(strings.TrimSpace(taskEngine.OpenAI.ResponseFormat))
		if responseFormat != "" && responseFormat != "json_schema" && responseFormat != "json_object" && responseFormat != "none" {
			return fmt.Errorf("modules.taskEngine.openai.responseFormat must be json_schema, json_object, or none")
		}
		if cooldown, err := time.ParseDuration(taskEngine.AICooldown); err != nil || cooldown <= 0 {
			return fmt.Errorf("modules.taskEngine.aiCooldown must be a positive Go duration")
		}
		if _, err := time.LoadLocation(taskEngine.Schedule.Timezone); err != nil {
			return fmt.Errorf("modules.taskEngine.schedule.timezone is invalid: %w", err)
		}
		if taskEngine.Schedule.Hour < 0 || taskEngine.Schedule.Hour > 23 || taskEngine.Schedule.Minute < 0 || taskEngine.Schedule.Minute > 59 || taskEngine.Schedule.PageSize <= 0 {
			return fmt.Errorf("modules.taskEngine.schedule hour, minute or pageSize is invalid")
		}
		if strings.TrimSpace(taskEngine.Schedule.LockKey) == "" {
			return fmt.Errorf("modules.taskEngine.schedule.lockKey is required")
		}
		executionTimeout, err := time.ParseDuration(taskEngine.Schedule.ExecutionTimeout)
		if err != nil || executionTimeout <= 0 {
			return fmt.Errorf("modules.taskEngine.schedule.executionTimeout must be a positive Go duration")
		}
		lockLease, err := time.ParseDuration(taskEngine.Schedule.LockLeaseDuration)
		if err != nil || lockLease <= 0 {
			return fmt.Errorf("modules.taskEngine.schedule.lockLeaseDuration must be a positive Go duration")
		}
		lockRenewInterval, err := time.ParseDuration(taskEngine.Schedule.LockRenewInterval)
		if err != nil || lockRenewInterval <= 0 || lockRenewInterval >= lockLease/2 {
			return fmt.Errorf("modules.taskEngine.schedule.lockRenewInterval must be positive and less than half lockLeaseDuration")
		}
		if taskEngine.Workers.Concurrency <= 0 {
			return fmt.Errorf("modules.taskEngine.workers.concurrency must be positive")
		}
		if taskEngine.AIConcurrency.Limit <= 0 || strings.TrimSpace(taskEngine.AIConcurrency.RedisKey) == "" {
			return fmt.Errorf("modules.taskEngine.aiConcurrency requires a positive limit and non-empty redisKey")
		}
		if strings.TrimSpace(taskEngine.Schedule.LockKey) == strings.TrimSpace(taskEngine.AIConcurrency.RedisKey) {
			return fmt.Errorf("modules.taskEngine.schedule.lockKey must differ from aiConcurrency.redisKey")
		}
		if !cfg.Platform.Redis.Enabled {
			return fmt.Errorf("TaskEngine requires platform.redis.enabled for AI permits and daily scan lock")
		}
		if taskEngine.Consumer.Enabled {
			if !strings.EqualFold(strings.TrimSpace(taskEngine.Consumer.Driver), "kafka") || !cfg.Platform.Kafka.Enabled {
				return fmt.Errorf("TaskEngine consumer requires platform Kafka")
			}
			if strings.TrimSpace(taskEngine.Consumer.Topic) == "" || strings.TrimSpace(taskEngine.Consumer.Group) == "" || strings.TrimSpace(taskEngine.Consumer.DLQTopic) == "" {
				return fmt.Errorf("modules.taskEngine.consumer topic, group and dlqTopic are required")
			}
		}
	}
	return nil
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(strings.TrimSpace(key), name) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
