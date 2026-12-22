package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestApplyServiceInstallEnvFallback(t *testing.T) {
	oldBackendURL := serviceBackendURL
	oldPort := servicePort
	oldAllowedOrigins := serviceAllowedOrigins
	t.Cleanup(func() {
		serviceBackendURL = oldBackendURL
		servicePort = oldPort
		serviceAllowedOrigins = oldAllowedOrigins
	})

	serviceBackendURL = "http://127.0.0.1:9090"
	servicePort = 18082
	serviceAllowedOrigins = ""
	t.Setenv("CODRIVER_BACKEND_URL", "http://gate-aicp.dev.halftrust.xyz")
	t.Setenv("CODRIVER_GATEWAY_PORT", "18083")
	t.Setenv("CODRIVER_ALLOWED_ORIGINS", "https://gate-codriver-test.gatexsecurity.com")

	applyServiceInstallEnvFallback()

	if serviceBackendURL != "http://gate-aicp.dev.halftrust.xyz" {
		t.Fatalf("serviceBackendURL = %q", serviceBackendURL)
	}
	if servicePort != 18083 {
		t.Fatalf("servicePort = %d", servicePort)
	}
	if serviceAllowedOrigins != "https://gate-codriver-test.gatexsecurity.com" {
		t.Fatalf("serviceAllowedOrigins = %q", serviceAllowedOrigins)
	}
}

func TestWriteConfigFileUsesResolvedServiceConfig(t *testing.T) {
	oldBackendURL := serviceBackendURL
	oldPort := servicePort
	oldAllowedOrigins := serviceAllowedOrigins
	t.Cleanup(func() {
		serviceBackendURL = oldBackendURL
		servicePort = oldPort
		serviceAllowedOrigins = oldAllowedOrigins
	})

	serviceBackendURL = "http://gate-aicp.dev.halftrust.xyz"
	servicePort = 18082
	serviceAllowedOrigins = "https://gate-codriver-test.gatexsecurity.com"

	dir := t.TempDir()
	configFile := filepath.Join(dir, "config.json")
	if err := writeConfigFile(configFile, dir); err != nil {
		t.Fatalf("writeConfigFile() error = %v", err)
	}

	data, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var cfg gatewayConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if cfg.BackendURL != serviceBackendURL || cfg.BackendURLLower != serviceBackendURL {
		t.Fatalf("backend url = %#v", cfg)
	}
	if cfg.Port != servicePort || cfg.PortLower != servicePort {
		t.Fatalf("port = %#v", cfg)
	}
	if len(cfg.AllowedOrigins) != 1 || cfg.AllowedOrigins[0] != serviceAllowedOrigins {
		t.Fatalf("allowed origins = %#v", cfg.AllowedOrigins)
	}
}

func TestServiceEnvironmentPersistsExplicitProviderPaths(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("CODRIVER_CODEX_PATH", "/Users/test/.local/bin/codex")
	t.Setenv("CODRIVER_CURSOR_PATH", "")
	t.Setenv("CODRIVER_CLAUDE_PATH", "")
	env := serviceEnvironment()
	if env["PATH"] != "/usr/bin:/bin" {
		t.Fatalf("PATH=%q", env["PATH"])
	}
	if env["CODRIVER_CODEX_PATH"] != "/Users/test/.local/bin/codex" {
		t.Fatalf("CODRIVER_CODEX_PATH=%q", env["CODRIVER_CODEX_PATH"])
	}
	if _, exists := env["CODRIVER_CURSOR_PATH"]; exists {
		t.Fatal("empty provider path must not be persisted")
	}
}
