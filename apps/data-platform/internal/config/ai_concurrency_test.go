package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
)

func TestLoadAIConcurrency(t *testing.T) {
	for _, tc := range []struct {
		name, yaml string
		limit      int
	}{
		{"default", "", 5},
		{"configured", "      limit: 3\n", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			data := "modules:\n  taskEngine:\n    aiConcurrency:\n" + tc.yaml + "      redisKey: gateai-aicp:task-engine:ai-permits\n"
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Modules.TaskEngine.AIConcurrency.Limit != tc.limit || cfg.Modules.TaskEngine.AIConcurrency.RedisKey != "gateai-aicp:task-engine:ai-permits" {
				t.Fatal("AI concurrency config not loaded")
			}
			if cfg.Modules.TaskEngine.Schedule.Hour != 8 || cfg.Modules.TaskEngine.Schedule.Timezone != "Asia/Shanghai" {
				t.Fatal("daily schedule changed")
			}
		})
	}
}

func TestAIConcurrencyValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*config.Config)
		want   string
	}{
		{"valid", func(c *config.Config) {}, ""},
		{"zero", func(c *config.Config) { c.Modules.TaskEngine.AIConcurrency.Limit = 0 }, "aiConcurrency"},
		{"negative", func(c *config.Config) { c.Modules.TaskEngine.AIConcurrency.Limit = -1 }, "aiConcurrency"},
		{"empty key", func(c *config.Config) { c.Modules.TaskEngine.AIConcurrency.RedisKey = " " }, "aiConcurrency"},
		{"disabled redis", func(c *config.Config) { c.Platform.Redis.Enabled = false }, "platform.redis"},
		{"empty address", func(c *config.Config) { c.Platform.Redis.Addr = "" }, "platform.redis"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Modules.TaskEngine.Enabled = true
			cfg.Modules.TaskEngine.Backend.BaseURL = "http://backend.test"
			cfg.Modules.TaskEngine.Backend.Headers["X-Service-Token"] = "test-token"
			cfg.Modules.TaskEngine.OpenAI.APIKey = "test-key"
			cfg.Modules.TaskEngine.OpenAI.Model = "test-model"
			cfg.Platform.Redis.Enabled = true
			cfg.Platform.Redis.Addr = "redis.test:6379"
			tc.mutate(&cfg)
			err := config.Validate(cfg)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want=%s", err, tc.want)
			}
		})
	}
}

func TestDailyScanWorkerConfigurationValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*config.Config)
		want   string
	}{
		{"valid", func(*config.Config) {}, ""},
		{"empty lock key", func(c *config.Config) { c.Modules.TaskEngine.Schedule.LockKey = " " }, "lockKey"},
		{"invalid execution timeout", func(c *config.Config) { c.Modules.TaskEngine.Schedule.ExecutionTimeout = "invalid" }, "executionTimeout"},
		{"invalid lock lease", func(c *config.Config) { c.Modules.TaskEngine.Schedule.LockLeaseDuration = "0s" }, "lockLeaseDuration"},
		{"renewal not below half lease", func(c *config.Config) { c.Modules.TaskEngine.Schedule.LockRenewInterval = "1m" }, "lockRenewInterval"},
		{"lock key conflicts with permits", func(c *config.Config) {
			c.Modules.TaskEngine.Schedule.LockKey = c.Modules.TaskEngine.AIConcurrency.RedisKey
		}, "must differ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Modules.TaskEngine.Enabled = true
			cfg.Modules.TaskEngine.Backend.BaseURL = "http://backend.test"
			cfg.Modules.TaskEngine.Backend.Headers["X-Service-Token"] = "test-token"
			cfg.Modules.TaskEngine.OpenAI.APIKey = "test-key"
			cfg.Modules.TaskEngine.OpenAI.Model = "test-model"
			cfg.Platform.Redis.Enabled = true
			cfg.Platform.Redis.Addr = "redis.test:6379"
			tc.mutate(&cfg)
			err := config.Validate(cfg)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want=%s", err, tc.want)
			}
		})
	}
}
