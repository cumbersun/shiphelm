package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestDefaultHasNoEnterpriseAddressesOrOldBranding(t *testing.T) {
	cfg := Default()
	if cfg.Name != "shiphelm-gateway" {
		t.Fatalf("Name = %q, want shiphelm-gateway", cfg.Name)
	}
	if cfg.Host != "127.0.0.1" {
		t.Fatalf("Host = %q, want 127.0.0.1", cfg.Host)
	}
	if cfg.BackendURL != "" {
		t.Fatalf("BackendURL must be empty by default, got %q", cfg.BackendURL)
	}
	if cfg.MCP.Registry != "" || cfg.MCP.PackageName != "" {
		t.Fatalf("MCP defaults must be empty, got %+v", cfg.MCP)
	}
	if cfg.SharedSecret != "" {
		t.Fatalf("SharedSecret must be empty by default")
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Default() without BackendURL must fail-closed on Validate()")
	}
}

func TestConfigValidateFailClosedCases(t *testing.T) {
	validBase := func() Config {
		cfg := Default()
		cfg.BackendURL = "http://127.0.0.1:9580"
		cfg.AllowedOrigins = []string{"http://localhost:5173"}
		cfg.ConversationAllowedOrigins = []string{"http://localhost:5173"}
		return cfg
	}

	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty backend url", func(c *Config) { c.BackendURL = "" }},
		{"whitespace backend url", func(c *Config) { c.BackendURL = "   " }},
		{"invalid backend scheme", func(c *Config) { c.BackendURL = "ftp://127.0.0.1:9580" }},
		{"backend url with userinfo", func(c *Config) { c.BackendURL = "http://user:pass@127.0.0.1:9580" }},
		{"non-loopback host 0.0.0.0", func(c *Config) { c.Host = "0.0.0.0" }},
		{"non-loopback host LAN IP", func(c *Config) { c.Host = "192.168.1.10" }},
		{"empty host", func(c *Config) { c.Host = "" }},
		{"port zero", func(c *Config) { c.Port = 0 }},
		{"port too large", func(c *Config) { c.Port = 65536 }},
		{"wildcard allowed origin", func(c *Config) { c.AllowedOrigins = []string{"*"} }},
		{"subdomain wildcard origin", func(c *Config) { c.AllowedOrigins = []string{"https://*.example.com"} }},
		{"origin with path", func(c *Config) { c.AllowedOrigins = []string{"https://app.example/path"} }},
		{"origin with query", func(c *Config) { c.AllowedOrigins = []string{"https://app.example?a=1"} }},
		{"origin with userinfo", func(c *Config) { c.AllowedOrigins = []string{"https://user@app.example"} }},
		{"wildcard conversation origin", func(c *Config) { c.ConversationAllowedOrigins = []string{"*"} }},
		{"invalid mcp registry", func(c *Config) { c.MCP.Registry = "not-a-url" }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validBase()
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected Validate() error for %s, got nil", tc.name)
			}
		})
	}

	t.Run("valid self-hosted config passes and normalizes", func(t *testing.T) {
		cfg := validBase()
		cfg.BackendURL = "https://backend.example.com:9580/"
		cfg.AllowedOrigins = []string{"https://app.example.com:8443/", "https://app.example.com:8443"}
		cfg.MCP.Registry = "https://registry.npmjs.org/"
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
		if cfg.BackendURL != "https://backend.example.com:9580" {
			t.Fatalf("BackendURL = %q", cfg.BackendURL)
		}
		if len(cfg.AllowedOrigins) != 1 || cfg.AllowedOrigins[0] != "https://app.example.com:8443" {
			t.Fatalf("AllowedOrigins = %#v", cfg.AllowedOrigins)
		}
		if cfg.MCP.Registry != "https://registry.npmjs.org" {
			t.Fatalf("MCP.Registry = %q", cfg.MCP.Registry)
		}
	})
}

func TestExampleConfigLoadsAndIsClean(t *testing.T) {
	examplePath := filepath.Join("..", "..", "etc", "gateway.example.yaml")
	cfg := Default()
	if err := conf.Load(examplePath, &cfg); err != nil {
		t.Fatalf("conf.Load(%s) failed: %v", examplePath, err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("example config failed Validate(): %v", err)
	}
	if strings.Contains(cfg.BackendURL, "fulltrust") || strings.Contains(cfg.MCP.Registry, "fulltrust") {
		t.Fatalf("example config contains enterprise domain: %+v", cfg)
	}
}
