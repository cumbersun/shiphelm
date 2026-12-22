package config

import (
	"testing"
	"time"
)

func TestValidateAgentMCPRejectsMissingProductionSecrets(t *testing.T) {
	tests := []struct {
		name string
		conf AgentMCPConf
	}{
		{name: "missing service token", conf: AgentMCPConf{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := Config{AgentMCP: tt.conf}
			config.Mode = "prod"
			if err := config.ValidateAgentMCP(); err == nil {
				t.Fatal("expected production config validation error")
			}
		})
	}
}

func TestValidateAgentMCPAllowsConfiguredProduction(t *testing.T) {
	config := Config{
		AgentMCP: AgentMCPConf{ServiceToken: "service-token"},
	}
	config.Mode = "prod"
	if err := config.ValidateAgentMCP(); err != nil {
		t.Fatalf("ValidateAgentMCP() error = %v", err)
	}
}

func TestContextV1CursorSecretPrefersDedicatedKeyAndFallsBackDuringRollout(t *testing.T) {
	config := Config{
		AgentMCP:   AgentMCPConf{ServiceToken: "service-token"},
		ContextMCP: ContextMCPConf{CursorKey: " context-cursor-key "},
	}
	if got := config.ContextV1CursorSecret(); got != "context-cursor-key" {
		t.Fatalf("dedicated cursor secret=%q", got)
	}

	config.ContextMCP.CursorKey = ""
	if got := config.ContextV1CursorSecret(); got != "service-token" {
		t.Fatalf("fallback cursor secret=%q", got)
	}
	if got := (*Config)(nil).ContextV1CursorSecret(); got != "" {
		t.Fatalf("nil config cursor secret=%q", got)
	}
}

func TestAgentMCPIdempotencyReplayWindowDefaultsToTenMinutes(t *testing.T) {
	var nilConfig *Config
	if got := nilConfig.AgentMCPIdempotencyReplayWindow(); got != 10*time.Minute {
		t.Fatalf("nil config: got %v", got)
	}
	for _, seconds := range []int{0, -1} {
		config := Config{AgentMCP: AgentMCPConf{IdempotencyReplayWindowSeconds: seconds}}
		if got := config.AgentMCPIdempotencyReplayWindow(); got != 10*time.Minute {
			t.Fatalf("seconds=%d: got %v", seconds, got)
		}
	}
	config := Config{AgentMCP: AgentMCPConf{IdempotencyReplayWindowSeconds: 90}}
	if got := config.AgentMCPIdempotencyReplayWindow(); got != 90*time.Second {
		t.Fatalf("configured: got %v", got)
	}
}
