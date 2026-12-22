package config

import (
	"time"

	"gateai_aicp/apps/event-consumer/internal/realtime"
)

type Config struct {
	Worker              WorkerConfig                     `yaml:"worker"`
	Consumer            ConsumerConfig                   `yaml:"consumer"`
	Dispatcher          DispatcherConfig                 `yaml:"dispatcher"`
	Database            DatabaseConfig                   `yaml:"database"`
	Databases           map[string]DatabaseClusterConfig `yaml:"Databases"`
	Topology            TopologyConfig                   `yaml:"topology"`
	Backfill            BackfillConfig                   `yaml:"backfill"`
	PermissionReconcile PermissionReconcileConfig        `yaml:"permissionReconcile"`
	Server              ServerConfig                     `yaml:"server"`
	// Realtime 是 REQ-3774 C-3 的实时信号投递：outbox 落库后多推一份到 Redis，
	// 供 backend 的 SSE 端点扇出给浏览器。关闭或未配置时整条链路无声降级，
	// 事件消费本身完全不受影响。
	Realtime realtime.Config `yaml:"realtime"`
}

type WorkerConfig struct {
	Env              string   `yaml:"env"`
	EnabledResources []string `yaml:"enabledResources"` // empty = all enabled
}

// IsResourceEnabled checks if a resource is enabled for processing.
// Empty EnabledResources means all resources are enabled.
func (w WorkerConfig) IsResourceEnabled(resource string) bool {
	if len(w.EnabledResources) == 0 {
		return true
	}
	for _, r := range w.EnabledResources {
		if r == resource {
			return true
		}
	}
	return false
}

type ConsumerConfig struct {
	PollIntervalMs int `yaml:"pollIntervalMs"`
	BatchSize      int `yaml:"batchSize"`
}

type DispatcherConfig struct {
	Enabled            bool   `yaml:"enabled"`
	WebhookUrl         string `yaml:"webhookUrl"`
	APIKey             string `yaml:"apiKey"`
	Authorization      string `yaml:"authorization"`
	TimeoutSec         int    `yaml:"timeoutSec"`
	MaxConcurrency     int    `yaml:"maxConcurrency"`
	MaxRetries         int    `yaml:"maxRetries"`
	BackoffBaseSec     int    `yaml:"backoffBaseSec"`
	BackfillIntervalMs int    `yaml:"backfillIntervalMs"`
}

// DatabaseConfig is the normalized runtime configuration. The lower-case
// database.dsn YAML remains supported for local development and rollback.
type DatabaseConfig struct {
	DSN             string        `yaml:"dsn"`
	MaxIdleConns    int           `yaml:"maxIdleConns"`
	MaxOpenConns    int           `yaml:"maxOpenConns"`
	ConnMaxIdleTime time.Duration `yaml:"-"`
	ConnMaxLifetime time.Duration `yaml:"-"`
}

// DatabaseClusterConfig mirrors the shared production Nacos database shape.
// event-consumer is a writer, so it connects to the first Sources entry.
type DatabaseClusterConfig struct {
	Sources             []DatabaseEndpoint `yaml:"Sources"`
	Replicas            []DatabaseEndpoint `yaml:"Replicas"`
	MaxIdleConns        int                `yaml:"MaxIdleConns"`
	MaxOpenConns        int                `yaml:"MaxOpenConns"`
	ConnMaxIdleTime     string             `yaml:"ConnMaxIdleTime"`
	ConnMaxLifetime     string             `yaml:"ConnMaxLifetime"`
	HostResolveInterval string             `yaml:"HostResolveInterval"`
	HealthCheckInterval string             `yaml:"HealthCheckInterval"`
	HealthCheckTimeout  string             `yaml:"HealthCheckTimeout"`
	DBStatusLogInterval string             `yaml:"DBStatusLogInterval"`
	SlowThreshold       string             `yaml:"SlowThreshold"`
	MaxHealthCheckRetry int                `yaml:"MaxHealthCheckRetry"`
	Policy              string             `yaml:"Policy"`
	TraceResolverMode   bool               `yaml:"TraceResolverMode"`
	LogLevel            string             `yaml:"LogLevel"`
	Role                string             `yaml:"Role"`
	ObserveInterval     string             `yaml:"ObserveInterval"`
}

type DatabaseEndpoint struct {
	Driver   string `yaml:"Driver"`
	Path     string `yaml:"Path"`
	Port     int    `yaml:"Port"`
	Dbname   string `yaml:"Dbname"`
	Username string `yaml:"Username"`
	Password string `yaml:"Password"`
	SslMode  string `yaml:"SslMode"`
}

type TopologyConfig struct {
	ResourceDir string `yaml:"resourceDir"`
	UseNacos    bool   `yaml:"useNacos"`
}

type BackfillConfig struct {
	AutoScan        bool   `yaml:"autoScan"`
	Since           string `yaml:"since"`
	WindowMinutes   int    `yaml:"windowMinutes"`
	PollIntervalSec int    `yaml:"pollIntervalSec"`
}

// PermissionReconcileConfig controls the one-time permission snapshot job.
// Generation is the durable idempotency key within one worker environment.
type PermissionReconcileConfig struct {
	Enabled    bool   `yaml:"enabled"`
	Generation string `yaml:"generation"`
	BatchSize  int    `yaml:"batchSize"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		Worker: WorkerConfig{Env: "default"},
		Consumer: ConsumerConfig{
			PollIntervalMs: 500,
			BatchSize:      100,
		},
		Dispatcher: DispatcherConfig{
			Enabled:            true,
			WebhookUrl:         "http://localhost:8080/webhook/codrive",
			TimeoutSec:         10,
			MaxConcurrency:     8,
			MaxRetries:         5,
			BackoffBaseSec:     10,
			BackfillIntervalMs: 1000,
		},
		Database: DatabaseConfig{
			MaxIdleConns:    5,
			MaxOpenConns:    20,
			ConnMaxLifetime: time.Hour,
		},
		Topology: TopologyConfig{
			ResourceDir: "./etc/resources",
			UseNacos:    false,
		},
		Backfill: BackfillConfig{
			AutoScan:        false,
			WindowMinutes:   60,
			PollIntervalSec: 300,
		},
		PermissionReconcile: PermissionReconcileConfig{BatchSize: 200},
		Server:              ServerConfig{Addr: "127.0.0.1:18088"},
	}
}

// PollInterval returns the poll interval as a time.Duration.
func (c ConsumerConfig) PollInterval() time.Duration {
	return time.Duration(c.PollIntervalMs) * time.Millisecond
}

// HTTPTimeout returns the HTTP timeout as a time.Duration.
func (d DispatcherConfig) HTTPTimeout() time.Duration {
	return time.Duration(d.TimeoutSec) * time.Second
}

// DispatchConcurrency returns the bounded parallelism used by the dispatcher.
// A zero value keeps existing Nacos configs backward compatible.
func (d DispatcherConfig) DispatchConcurrency() int {
	if d.MaxConcurrency <= 0 {
		return 8
	}
	return d.MaxConcurrency
}

// IsAutoBackfillEnabled returns true if auto backfill is enabled and since is configured.
func (b BackfillConfig) IsAutoBackfillEnabled() bool {
	return b.AutoScan && b.Since != ""
}

// BackfillPollInterval returns the backfill poll interval as a time.Duration.
func (b BackfillConfig) PollInterval() time.Duration {
	return time.Duration(b.PollIntervalSec) * time.Second
}
