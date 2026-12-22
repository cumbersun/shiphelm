package cmd

import (
	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"testing"
)

func TestLifecycleCommandsRegistered(t *testing.T) {
	for _, name := range []string{"start", "stop", "status", "restart"} {
		cmd, _, err := rootCmd.Find([]string{name})
		if err != nil || cmd == rootCmd || cmd.Name() != name {
			t.Fatalf("missing command %s", name)
		}
	}
}

func TestInstalledOriginsWinOverInheritedEnvironment(t *testing.T) {
	t.Setenv("CODRIVER_CONVERSATION_ORIGINS", "http://localhost:5173")
	cfg := config.Config{ConversationAllowedOrigins: []string{"https://front.test.example"}}
	applyEnvFallback(&cfg, true)
	if len(cfg.ConversationAllowedOrigins) != 1 || cfg.ConversationAllowedOrigins[0] != "https://front.test.example" {
		t.Fatal("inherited environment overrode installed origins")
	}
}

func TestLiveInstanceWithoutSocketIsNotConsideredStopped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	unlock, err := lifecycle.Lock(managementDir(), "instance.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	_, running, err := managedState("unused.json", 18082)
	if !running || err == nil {
		t.Fatal("unreachable management socket treated as stopped")
	}
}
