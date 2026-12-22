package config

import (
	"fmt"
	"time"
)

type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Runtime  RuntimeConfig  `yaml:"runtime"`
	Platform PlatformConfig `yaml:"platform"`
	Modules  ModulesConfig  `yaml:"modules"`
}

type ServerConfig struct {
	Addr          string              `yaml:"addr"`
	ManualConsume ManualConsumeConfig `yaml:"manualConsume"`
	BackfillJobs  BackfillJobsConfig  `yaml:"backfillJobs"`
}

// ManualConsumeConfig controls the dev-only HTTP endpoint that constructs one
// in-memory delivery and invokes the real Context consumer processing entry.
// It bypasses the main Kafka read only; Retry/DLQ handling remains unchanged.
type ManualConsumeConfig struct {
	Enabled      bool   `yaml:"enabled"`
	Path         string `yaml:"path"`
	MaxBodyBytes int64  `yaml:"maxBodyBytes"`
	Timeout      string `yaml:"timeout"`
	Token        string `yaml:"token"`
}

// BackfillJobsConfig controls the internal asynchronous backfill job API and
// the independent worker that leases and executes persisted jobs. The HTTP
// process only creates and reads job records; it never runs a backfill inline.
type BackfillJobsConfig struct {
	Enabled           bool   `yaml:"enabled"`
	Path              string `yaml:"path"`
	Token             string `yaml:"token"`
	Collection        string `yaml:"collection"`
	PollInterval      string `yaml:"pollInterval"`
	LeaseDuration     string `yaml:"leaseDuration"`
	HeartbeatInterval string `yaml:"heartbeatInterval"`
}

type RuntimeConfig struct {
	Env             string `yaml:"env"`
	ShutdownTimeout string `yaml:"shutdownTimeout"`
}

func (c RuntimeConfig) ShutdownDuration() (time.Duration, error) {
	duration, err := time.ParseDuration(c.ShutdownTimeout)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("runtime.shutdownTimeout must be a positive Go duration: %q", c.ShutdownTimeout)
	}
	return duration, nil
}

type PlatformConfig struct {
	Postgres       PostgresConfig       `yaml:"postgres"`
	Mongo          MongoConfig          `yaml:"mongo"`
	Redis          RedisConfig          `yaml:"redis"`
	Kafka          KafkaConfig          `yaml:"kafka"`
	ObjectStorage  ObjectStorageConfig  `yaml:"objectStorage"`
	Parser         ParserConfig         `yaml:"parser"`
	Observability  ObservabilityConfig  `yaml:"observability"`
	DefaultWorkers DefaultWorkersConfig `yaml:"defaultWorkers"`
}

type PostgresConfig struct {
	SourceDSN       string `yaml:"sourceDsn"`
	MaxOpenConns    int    `yaml:"maxOpenConns"`
	MaxIdleConns    int    `yaml:"maxIdleConns"`
	ConnMaxLifetime string `yaml:"connMaxLifetime"`
}

type MongoConfig struct {
	Enabled  bool   `yaml:"enabled"`
	URI      string `yaml:"uri"`
	Database string `yaml:"database"`
}

type RedisConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Type     string `yaml:"type"`
	TLS      bool   `yaml:"tls"`
	Addr     string `yaml:"addr"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

type KafkaConfig struct {
	Enabled bool     `yaml:"enabled"`
	Brokers []string `yaml:"brokers"`
}

type ObjectStorageConfig struct {
	Enabled        bool   `yaml:"enabled"`
	Region         string `yaml:"region"`
	Endpoint       string `yaml:"endpoint"`
	AccessKey      string `yaml:"accessKey"`
	SecretKey      string `yaml:"secretKey"`
	ForcePathStyle bool   `yaml:"forcePathStyle"`
}

type ParserConfig struct {
	MaxFileBytes  int64              `yaml:"maxFileBytes"`
	Timeout       string             `yaml:"timeout"`
	TempDir       string             `yaml:"tempDir"`
	ChunkMaxRunes int                `yaml:"chunkMaxRunes"`
	ChunkMaxLines int                `yaml:"chunkMaxLines"`
	LegacyOffice  LegacyOfficeConfig `yaml:"legacyOffice"`
	OCR           OCRConfig          `yaml:"ocr"`
}

type LegacyOfficeConfig struct {
	LibreOfficePath string `yaml:"libreOfficePath"`
}

type OCRConfig struct {
	Enabled         bool   `yaml:"enabled"`
	TesseractPath   string `yaml:"tesseractPath"`
	PDFToPPMPath    string `yaml:"pdfToPpmPath"`
	RSVGConvertPath string `yaml:"rsvgConvertPath"`
	AVIFDecPath     string `yaml:"avifDecPath"`
	Languages       string `yaml:"languages"`
	PageSegMode     int    `yaml:"pageSegMode"`
	MaxPages        int    `yaml:"maxPages"`
	DPI             int    `yaml:"dpi"`
	MaxOutputBytes  int64  `yaml:"maxOutputBytes"`
}

type ObservabilityConfig struct {
	MetricsPath string `yaml:"metricsPath"`
}

type DefaultWorkersConfig struct {
	Concurrency int `yaml:"concurrency"`
	QueueSize   int `yaml:"queueSize"`
}

type ModulesConfig struct {
	Context     ContextModuleConfig     `yaml:"context"`
	TaskEngine  TaskEngineModuleConfig  `yaml:"taskEngine"`
	BugProgress BugProgressModuleConfig `yaml:"bugProgress"`
}

type BugProgressModuleConfig struct {
	Enabled     bool                     `yaml:"enabled"`
	Consumer    TaskEngineConsumerConfig `yaml:"consumer"`
	Workers     TaskEngineWorkersConfig  `yaml:"workers"`
	PageSize    int                      `yaml:"pageSize"`
	ScanLockKey string                   `yaml:"scanLockKey"`
}

type TaskEngineModuleConfig struct {
	Enabled       bool                          `yaml:"enabled"`
	Backend       TaskEngineBackendConfig       `yaml:"backend"`
	OpenAI        TaskEngineOpenAIConfig        `yaml:"openai"`
	Consumer      TaskEngineConsumerConfig      `yaml:"consumer"`
	Workers       TaskEngineWorkersConfig       `yaml:"workers"`
	AICooldown    string                        `yaml:"aiCooldown"`
	Schedule      TaskEngineScheduleConfig      `yaml:"schedule"`
	AIConcurrency TaskEngineAIConcurrencyConfig `yaml:"aiConcurrency"`
}

type TaskEngineAIConcurrencyConfig struct {
	Limit    int    `yaml:"limit"`
	RedisKey string `yaml:"redisKey"`
}

type TaskEngineBackendConfig struct {
	BaseURL string            `yaml:"baseUrl"`
	Timeout string            `yaml:"timeout"`
	Headers map[string]string `yaml:"headers"`
}

type TaskEngineOpenAIConfig struct {
	APIKey          string            `yaml:"apiKey"`
	BaseURL         string            `yaml:"baseUrl"`
	Model           string            `yaml:"model"`
	UseResponseAPI  bool              `yaml:"useResponseApi"`
	ResponseFormat  string            `yaml:"responseFormat"`
	Timeout         string            `yaml:"timeout"`
	MaxOutputTokens int64             `yaml:"maxOutputTokens"`
	Headers         map[string]string `yaml:"headers"`
}

type TaskEngineConsumerConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Driver   string `yaml:"driver"`
	Topic    string `yaml:"topic"`
	Group    string `yaml:"group"`
	DLQTopic string `yaml:"dlqTopic"`
}

type TaskEngineWorkersConfig struct {
	Concurrency int `yaml:"concurrency"`
}

type TaskEngineScheduleConfig struct {
	Timezone         string `yaml:"timezone"`
	Hour             int    `yaml:"hour"`
	Minute           int    `yaml:"minute"`
	PageSize         int    `yaml:"pageSize"`
	ExecutionTimeout string `yaml:"executionTimeout"`
	LockKey          string `yaml:"lockKey"`
	// LockLeaseDuration is the Redis TTL. LockRenewInterval must stay below
	// half this value so one transient slow renewal does not permit overlap.
	LockLeaseDuration string `yaml:"lockLeaseDuration"`
	LockRenewInterval string `yaml:"lockRenewInterval"`
}

type ContextModuleConfig struct {
	Enabled     bool                  `yaml:"enabled"`
	NamespaceID string                `yaml:"namespaceId"`
	Consumer    ContextConsumerConfig `yaml:"consumer"`
	Workers     ContextWorkersConfig  `yaml:"workers"`
	Features    ContextFeaturesConfig `yaml:"features"`
}

type ContextConsumerConfig struct {
	Enabled         bool   `yaml:"enabled"`
	Driver          string `yaml:"driver"`
	FileTopic       string `yaml:"fileTopic"`
	FileRetryTopic  string `yaml:"fileRetryTopic"`
	DLQTopic        string `yaml:"dlqTopic"`
	FileGroup       string `yaml:"fileGroup"`
	RetryGroup      string `yaml:"retryGroup"`
	RetryMax        int    `yaml:"retryMax"`
	RetryBackoff    string `yaml:"retryBackoff"`
	RetryBackoffMax string `yaml:"retryBackoffMax"`
}

type ContextWorkersConfig struct {
	FileConcurrency  int `yaml:"fileConcurrency"`
	RetryConcurrency int `yaml:"retryConcurrency"`
}

type ContextFeaturesConfig struct {
	FileConsumer     bool `yaml:"fileConsumer"`
	Reconcile        bool `yaml:"reconcile"`
	HistoricalWorker bool `yaml:"historicalWorker"`
}

func DefaultConfig() Config {
	return Config{
		Server: ServerConfig{
			Addr: "127.0.0.1:18089",
			ManualConsume: ManualConsumeConfig{
				Path:         "/internal/dev/context/consume",
				MaxBodyBytes: 1024 * 1024,
				Timeout:      "3m",
			},
			BackfillJobs: BackfillJobsConfig{
				Path:              "/internal/admin/data/backfill-jobs",
				Collection:        "ctx_backfill_jobs",
				PollInterval:      "2s",
				LeaseDuration:     "2m",
				HeartbeatInterval: "20s",
			},
		},
		Runtime: RuntimeConfig{Env: "local", ShutdownTimeout: "15s"},
		Platform: PlatformConfig{
			Postgres: PostgresConfig{
				MaxOpenConns:    30,
				MaxIdleConns:    10,
				ConnMaxLifetime: "1h",
			},
			Parser: ParserConfig{
				MaxFileBytes:  50 * 1024 * 1024,
				Timeout:       "2m",
				ChunkMaxRunes: 2000,
				ChunkMaxLines: 80,
				LegacyOffice:  LegacyOfficeConfig{LibreOfficePath: "soffice"},
				OCR: OCRConfig{
					TesseractPath: "tesseract", PDFToPPMPath: "pdftoppm",
					RSVGConvertPath: "rsvg-convert", AVIFDecPath: "avifdec", Languages: "chi_sim+eng",
					PageSegMode: 6, MaxPages: 100, DPI: 200, MaxOutputBytes: 20 * 1024 * 1024,
				},
			},
			Observability: ObservabilityConfig{MetricsPath: "/metrics"},
			DefaultWorkers: DefaultWorkersConfig{
				Concurrency: 4,
				QueueSize:   64,
			},
		},
		Modules: ModulesConfig{
			Context: ContextModuleConfig{
				Enabled:     true,
				NamespaceID: "default",
				Consumer: ContextConsumerConfig{
					Driver:          "mock",
					RetryMax:        16,
					RetryBackoff:    "5s",
					RetryBackoffMax: "5m",
				},
				Workers: ContextWorkersConfig{
					FileConcurrency:  2,
					RetryConcurrency: 4,
				},
			},
			BugProgress: BugProgressModuleConfig{
				Consumer: TaskEngineConsumerConfig{Enabled: true, Driver: "kafka", Topic: "gateai-aicp-bug-progress", Group: "gateai-aicp-bug-progress", DLQTopic: "gateai-aicp-bug-progress-dlq"},
				Workers:  TaskEngineWorkersConfig{Concurrency: 2}, PageSize: 200, ScanLockKey: "gateai-aicp:bug-progress:scan-lock",
			},
			TaskEngine: TaskEngineModuleConfig{
				AIConcurrency: TaskEngineAIConcurrencyConfig{Limit: 5, RedisKey: "gateai-aicp:task-engine:ai-permits"},
				Backend:       TaskEngineBackendConfig{Timeout: "15s", Headers: map[string]string{}},
				OpenAI:        TaskEngineOpenAIConfig{Timeout: "60s", MaxOutputTokens: 1024, ResponseFormat: "json_schema", Headers: map[string]string{}},
				Consumer:      TaskEngineConsumerConfig{Driver: "kafka", DLQTopic: "gateai-aicp-task-progress-dlq"},
				Workers:       TaskEngineWorkersConfig{Concurrency: 2},
				AICooldown:    "30m",
				Schedule: TaskEngineScheduleConfig{
					Timezone: "Asia/Shanghai", Hour: 8, Minute: 0, PageSize: 100,
					ExecutionTimeout: "30m", LockKey: "gateai-aicp:task-engine:daily-scan-lock",
					LockLeaseDuration: "2m", LockRenewInterval: "30s",
				},
			},
		},
	}
}
