package config

import (
	"strings"
	"testing"
)

func TestValidatePermissionReconcile(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Database.DSN = "postgres://example"
	cfg.Dispatcher.Enabled = false

	if err := validate(cfg); err != nil {
		t.Fatalf("disabled default config should validate: %v", err)
	}

	cfg.PermissionReconcile.Enabled = true
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "generation is required") {
		t.Fatalf("enabled reconcile without generation error = %v", err)
	}

	cfg.PermissionReconcile.Generation = "permission-v1"
	if err := validate(cfg); err != nil {
		t.Fatalf("enabled reconcile with generation should validate: %v", err)
	}

	cfg.PermissionReconcile.BatchSize = -1
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "batchSize must be positive") {
		t.Fatalf("negative batch size error = %v", err)
	}
}

func TestDefaultPermissionReconcileIsDisabled(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.PermissionReconcile.Enabled {
		t.Fatal("permission reconcile must default to disabled")
	}
	if cfg.PermissionReconcile.BatchSize != 200 {
		t.Fatalf("batchSize = %d, want 200", cfg.PermissionReconcile.BatchSize)
	}
}

func TestDispatcherBackfillIntervalValidation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Database.DSN = "postgres://example"
	cfg.Dispatcher.Enabled = false
	if cfg.Dispatcher.BackfillIntervalMs != 1000 {
		t.Fatalf("backfillIntervalMs = %d, want 1000", cfg.Dispatcher.BackfillIntervalMs)
	}

	cfg.Dispatcher.BackfillIntervalMs = -1
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "backfillIntervalMs must not be negative") {
		t.Fatalf("negative backfill interval error = %v", err)
	}
}
