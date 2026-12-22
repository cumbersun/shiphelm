package config

import (
	"bytes"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

const defaultDatabaseKey = "default"

// Load reads a YAML config file and returns a Config,
// merging with defaults for any missing fields.
func Load(path string) (Config, error) {
	cfg := DefaultConfig()
	if err := godotenv.Load(".env"); err != nil && !os.IsNotExist(err) {
		return cfg, fmt.Errorf("load event-consumer .env: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}

	expanded := []byte(os.ExpandEnv(string(data)))
	bootstrap, err := decodeNacosBootstrap(expanded)
	if err != nil {
		return cfg, err
	}
	usingNacos := bootstrap != nil
	if usingNacos {
		if !isNacosEnabled() {
			return cfg, fmt.Errorf("Nacos bootstrap config requires NACOS_ENABLED=true")
		}
		remote, err := loadRemoteConfig(*bootstrap)
		if err != nil {
			return cfg, fmt.Errorf("load config from nacos: %w", err)
		}
		cfg = remote
	} else {
		decoder := yaml.NewDecoder(bytes.NewReader(expanded))
		decoder.KnownFields(true)
		if err := decoder.Decode(&cfg); err != nil {
			return cfg, err
		}
	}
	if err := normalizeProductionDatabase(&cfg); err != nil {
		if usingNacos {
			return cfg, fmt.Errorf("nacos config invalid: %w", err)
		}
		return cfg, err
	}
	// Nacos decoding starts from a zero-value Config instead of DefaultConfig.
	// Keep existing remote configs valid when this optional section is absent.
	if cfg.PermissionReconcile.BatchSize == 0 {
		cfg.PermissionReconcile.BatchSize = 200
	}

	// Override env from environment variable if set.
	if e := os.Getenv("AICP_ENV"); e != "" {
		cfg.Worker.Env = e
	}
	if raw := os.Getenv("EVENT_CONSUMER_DISPATCH_ENABLED"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return cfg, fmt.Errorf("EVENT_CONSUMER_DISPATCH_ENABLED must be true or false: %w", err)
		}
		cfg.Dispatcher.Enabled = enabled
	}
	if dsn := os.Getenv("EVENT_CONSUMER_DSN"); dsn != "" {
		cfg.Database.DSN = dsn
	}
	if webhookURL := os.Getenv("EVENT_CONSUMER_WEBHOOK_URL"); webhookURL != "" {
		cfg.Dispatcher.WebhookUrl = webhookURL
	}
	if apiKey := os.Getenv("EVENT_CONSUMER_NEXUS_API_KEY"); apiKey != "" {
		cfg.Dispatcher.APIKey = apiKey
	}
	if authorization := os.Getenv("EVENT_CONSUMER_NEXUS_AUTHORIZATION"); authorization != "" {
		cfg.Dispatcher.Authorization = authorization
	}
	if addr := os.Getenv("EVENT_CONSUMER_ADDR"); addr != "" {
		cfg.Server.Addr = addr
	}

	if err := validate(cfg); err != nil {
		if usingNacos {
			return cfg, fmt.Errorf("nacos config invalid: %w", err)
		}
		return cfg, err
	}
	return cfg, nil
}

func normalizeProductionDatabase(cfg *Config) error {
	if len(cfg.Databases) == 0 {
		return nil
	}
	cluster, ok := cfg.Databases[defaultDatabaseKey]
	if !ok {
		return fmt.Errorf("Databases.%s is required", defaultDatabaseKey)
	}
	if len(cluster.Sources) == 0 {
		return fmt.Errorf("Databases.%s.Sources must contain at least one writable PostgreSQL source", defaultDatabaseKey)
	}

	dsn, err := endpointDSN(cluster.Sources[0])
	if err != nil {
		return fmt.Errorf("Databases.%s.Sources[0]: %w", defaultDatabaseKey, err)
	}
	idleTime, err := parseDurationField("ConnMaxIdleTime", cluster.ConnMaxIdleTime)
	if err != nil {
		return err
	}
	lifetime, err := parseDurationField("ConnMaxLifetime", cluster.ConnMaxLifetime)
	if err != nil {
		return err
	}

	cfg.Database.DSN = dsn
	if cluster.MaxIdleConns > 0 {
		cfg.Database.MaxIdleConns = cluster.MaxIdleConns
	}
	if cluster.MaxOpenConns > 0 {
		cfg.Database.MaxOpenConns = cluster.MaxOpenConns
	}
	if idleTime > 0 {
		cfg.Database.ConnMaxIdleTime = idleTime
	}
	if lifetime > 0 {
		cfg.Database.ConnMaxLifetime = lifetime
	}
	return nil
}

func endpointDSN(endpoint DatabaseEndpoint) (string, error) {
	driver := strings.ToLower(strings.TrimSpace(endpoint.Driver))
	if driver != "postgres" && driver != "postgresql" && driver != "pgx" {
		return "", fmt.Errorf("unsupported Driver %q; expected postgres", endpoint.Driver)
	}
	if endpoint.Path == "" || endpoint.Port <= 0 || endpoint.Dbname == "" || endpoint.Username == "" {
		return "", fmt.Errorf("Path, Port, Dbname and Username are required")
	}
	sslMode := endpoint.SslMode
	if sslMode == "" {
		sslMode = "disable"
	}
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(endpoint.Username, endpoint.Password),
		Host:   net.JoinHostPort(endpoint.Path, strconv.Itoa(endpoint.Port)),
		Path:   "/" + endpoint.Dbname,
	}
	query := u.Query()
	query.Set("sslmode", sslMode)
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func parseDurationField(name, raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("Databases.%s.%s must be a positive Go duration: %q", defaultDatabaseKey, name, raw)
	}
	return value, nil
}

func validate(cfg Config) error {
	if cfg.Worker.Env == "" {
		return fmt.Errorf("worker.env is required")
	}
	if cfg.Consumer.PollIntervalMs <= 0 || cfg.Consumer.BatchSize <= 0 {
		return fmt.Errorf("consumer pollIntervalMs and batchSize must be positive")
	}
	if cfg.Database.DSN == "" {
		return fmt.Errorf("database.dsn or Databases.default.Sources is required")
	}
	if cfg.Database.MaxIdleConns < 0 || cfg.Database.MaxOpenConns <= 0 {
		return fmt.Errorf("database connection limits are invalid")
	}
	if cfg.Topology.ResourceDir == "" {
		return fmt.Errorf("topology.resourceDir is required")
	}
	if cfg.Topology.UseNacos {
		return fmt.Errorf("topology.useNacos is not implemented; use local resourceDir")
	}
	if cfg.Dispatcher.Enabled {
		if _, err := url.ParseRequestURI(cfg.Dispatcher.WebhookUrl); err != nil {
			return fmt.Errorf("dispatcher.webhookUrl is invalid: %w", err)
		}
		if cfg.Dispatcher.TimeoutSec <= 0 || cfg.Dispatcher.MaxRetries <= 0 || cfg.Dispatcher.BackoffBaseSec <= 0 {
			return fmt.Errorf("dispatcher timeoutSec, maxRetries and backoffBaseSec must be positive")
		}
		if strings.TrimSpace(cfg.Dispatcher.APIKey) == "" {
			return fmt.Errorf("dispatcher API key is required")
		}
		if strings.TrimSpace(cfg.Dispatcher.Authorization) == "" {
			return fmt.Errorf("dispatcher authorization is required")
		}
	}
	if cfg.Dispatcher.BackfillIntervalMs < 0 {
		return fmt.Errorf("dispatcher.backfillIntervalMs must not be negative")
	}
	if cfg.Backfill.AutoScan {
		if _, err := time.Parse(time.RFC3339, cfg.Backfill.Since); err != nil {
			return fmt.Errorf("backfill.since must be RFC3339 when autoScan is enabled: %w", err)
		}
	}
	if cfg.Backfill.WindowMinutes <= 0 || cfg.Backfill.PollIntervalSec <= 0 {
		return fmt.Errorf("backfill windowMinutes and pollIntervalSec must be positive")
	}
	if cfg.PermissionReconcile.Enabled && strings.TrimSpace(cfg.PermissionReconcile.Generation) == "" {
		return fmt.Errorf("permissionReconcile.generation is required when enabled")
	}
	if cfg.PermissionReconcile.BatchSize <= 0 {
		return fmt.Errorf("permissionReconcile.batchSize must be positive")
	}
	if cfg.Server.Addr == "" {
		return fmt.Errorf("server.addr is required")
	}
	return nil
}
