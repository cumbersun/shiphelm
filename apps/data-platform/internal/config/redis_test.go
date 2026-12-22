package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
)

func TestLoadRedisModes(t *testing.T) {
	for _, tc := range []struct {
		name, fields, wantError string
	}{
		{"legacy node", "    db: 2\n", ""},
		{"explicit node", "    type: node\n    tls: false\n    db: 2\n", ""},
		{"cluster TLS", "    type: cluster\n    tls: true\n    db: 0\n", ""},
		{"normalized cluster", "    type: ' CLUSTER '\n", ""},
		{"cluster database", "    type: cluster\n    db: 2\n", "platform.redis.db"},
		{"unknown mode", "    type: sentinel\n", "platform.redis.type"},
		{"negative database", "    db: -1\n", "platform.redis.db"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "redis.yaml")
			data := "platform:\n  redis:\n    enabled: true\n    addr: redis.test:6379\n" + tc.fields
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := config.Load(path)
			if tc.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("error=%v, want %q", err, tc.wantError)
			}
		})
	}
}

func TestLoadRedisEnvironmentOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "redis.yaml")
	if err := os.WriteFile(path, []byte("platform:\n  redis:\n    enabled: true\n    type: node\n    tls: false\n    addr: old:6379\n    db: 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATA_PLATFORM_REDIS_TYPE", "cluster")
	t.Setenv("DATA_PLATFORM_REDIS_TLS", "true")
	t.Setenv("DATA_PLATFORM_REDIS_ADDR", " a:6379, b:6379 ")
	t.Setenv("DATA_PLATFORM_REDIS_DB", "0")
	t.Setenv("DATA_PLATFORM_REDIS_USERNAME", "user")
	t.Setenv("DATA_PLATFORM_REDIS_PASSWORD", "password")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Platform.Redis
	if r.Type != "cluster" || !r.TLS || len(r.Addresses()) != 2 || r.DB != 0 || r.Username != "user" || r.Password != "password" {
		t.Fatal("Redis environment overrides not applied")
	}
	t.Setenv("DATA_PLATFORM_REDIS_TLS", "false")
	cfg, err = config.Load(path)
	if err != nil || cfg.Platform.Redis.TLS {
		t.Fatalf("TLS false override failed: %v", err)
	}
	t.Setenv("DATA_PLATFORM_REDIS_TLS", "invalid")
	if _, err := config.Load(path); err == nil || !strings.Contains(err.Error(), "DATA_PLATFORM_REDIS_TLS") {
		t.Fatalf("invalid TLS accepted: %v", err)
	}
}

func TestValidateRedisAddressAndDisabledConfig(t *testing.T) {
	for _, tc := range []struct {
		mode, addr     string
		enabled, valid bool
	}{
		{"cluster", " , , ", true, false},
		{"cluster", " a:6379, , b:6379 ", true, true},
		{"node", "a:6379,b:6379", true, false},
		{"node", " ", true, false},
		{"", "", false, true},
	} {
		cfg := config.DefaultConfig()
		cfg.Platform.Redis = config.RedisConfig{Enabled: tc.enabled, Type: tc.mode, Addr: tc.addr}
		err := config.Validate(cfg)
		if (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
