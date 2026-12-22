package app_test

import (
	"testing"

	"gateai_aicp/apps/data-platform/internal/app"
	"gateai_aicp/apps/data-platform/internal/config"
)

func TestNewRegistersContextModule(t *testing.T) {
	cfg := config.DefaultConfig()
	application, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	names := application.ConsumerNames()
	if len(names) != 1 || names[0] != "context" {
		t.Fatalf("consumer names = %v", names)
	}
}

func TestNewCanDisableContextModule(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Modules.Context.Enabled = false
	application, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if names := application.ConsumerNames(); len(names) != 0 {
		t.Fatalf("consumer names = %v", names)
	}
}
