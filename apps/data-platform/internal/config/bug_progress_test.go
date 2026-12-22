package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestBugProgressConfigurationIndependentOfAI(t *testing.T) {
	base := DefaultConfig()
	base.Modules.BugProgress.Enabled = true
	base.Modules.TaskEngine.Backend.BaseURL = "http://backend.test"
	base.Modules.TaskEngine.Backend.Headers["X-Service-Token"] = "test"
	base.Modules.BugProgress.Consumer.Enabled = false
	base.Platform.Postgres.SourceDSN = "postgres://test@localhost/test"
	base.Platform.Redis.Enabled = true
	base.Platform.Redis.Addr = "redis.test:6379"
	if err := Validate(base); err != nil {
		t.Fatalf("Bug rules must start without taskEngine/OpenAI: %v", err)
	}
	for _, tt := range []struct {
		name, want string
		change     func(*Config)
	}{
		{"address", "modules.taskEngine.backend.baseUrl", func(c *Config) { c.Modules.TaskEngine.Backend.BaseURL = "invalid" }},
		{"timeout", "modules.taskEngine.backend.timeout", func(c *Config) { c.Modules.TaskEngine.Backend.Timeout = "31s" }},
		{"token", "X-Service-Token", func(c *Config) { c.Modules.TaskEngine.Backend.Headers = map[string]string{} }},
		{"postgres", "PostgreSQL", func(c *Config) { c.Platform.Postgres.SourceDSN = "" }},
		{"redis", "Redis", func(c *Config) { c.Platform.Redis.Enabled = false }},
		{"lock isolation", "scanLockKey", func(c *Config) { c.Modules.BugProgress.ScanLockKey = c.Modules.TaskEngine.Schedule.LockKey }},
		{"page limit", "pageSize", func(c *Config) { c.Modules.BugProgress.PageSize = 1001 }},
		{"topic isolation", "independent", func(c *Config) {
			c.Platform.Kafka.Enabled = true
			c.Platform.Kafka.Brokers = []string{"localhost:9092"}
			c.Modules.BugProgress.Consumer.Enabled = true
			c.Modules.TaskEngine.Consumer.Topic = c.Modules.BugProgress.Consumer.Topic
		}},
		{"group isolation", "independent", func(c *Config) {
			c.Platform.Kafka.Enabled = true
			c.Platform.Kafka.Brokers = []string{"localhost:9092"}
			c.Modules.BugProgress.Consumer.Enabled = true
			c.Modules.TaskEngine.Consumer.Group = c.Modules.BugProgress.Consumer.Group
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := base
			tt.change(&c)
			if err := Validate(c); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want %s: %v", tt.want, err)
			}
		})
	}
}

func TestBugProgressSharedYAMLAndEnvironment(t *testing.T) {
	// Nacos and local files use the same strict YAML decoder and environment overrides.
	const document = `
platform:
  postgres:
    sourceDsn: postgres://test@localhost/test
  redis:
    enabled: true
    addr: redis.test:6379
modules:
  taskEngine:
    enabled: false
    backend:
      baseUrl: https://shared-backend.invalid
      timeout: 3s
      headers:
        X-Service-Token: shared-test-token
    openai:
      apiKey: shared-model-test-key
      model: shared-model
  bugProgress:
    enabled: true
    consumer:
      enabled: false
`
	cfg := DefaultConfig()
	decoder := yaml.NewDecoder(strings.NewReader(document))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATA_PLATFORM_TASK_ENGINE_BACKEND_BASE_URL", "https://override-backend.invalid")
	t.Setenv("DATA_PLATFORM_TASK_ENGINE_OPENAI_MODEL", "override-model")
	if err := applyEnvironmentOverrides(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Modules.TaskEngine.Backend.BaseURL != "https://override-backend.invalid" || cfg.Modules.TaskEngine.OpenAI.Model != "override-model" {
		t.Fatal("shared environment overrides were not applied")
	}
	if err := validateBugProgress(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestBugProgressRejectsDuplicateConnectionConfiguration(t *testing.T) {
	for _, field := range []string{"backend", "openai"} {
		t.Run(field, func(t *testing.T) {
			cfg := DefaultConfig()
			decoder := yaml.NewDecoder(strings.NewReader("modules:\n  bugProgress:\n    " + field + ": {}\n"))
			decoder.KnownFields(true)
			if err := decoder.Decode(&cfg); err == nil || !strings.Contains(err.Error(), field) {
				t.Fatalf("duplicate %s config should be rejected: %v", field, err)
			}
		})
	}
}
