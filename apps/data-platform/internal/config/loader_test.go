package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
)

func TestLoadKeepsDefaultsAndReadsContextModule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := []byte(`
server:
  addr: 127.0.0.1:19000
runtime:
  env: test
  shutdownTimeout: 5s
modules:
  context:
    enabled: true
    namespaceId: test-namespace
`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Modules.Context.NamespaceID != "test-namespace" {
		t.Fatalf("namespace = %q", cfg.Modules.Context.NamespaceID)
	}
	if cfg.Platform.DefaultWorkers.Concurrency != 4 {
		t.Fatalf("default concurrency = %d", cfg.Platform.DefaultWorkers.Concurrency)
	}
}

func TestValidateRejectsIncompleteEnabledOCR(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Platform.Parser.OCR.Enabled = true
	cfg.Platform.Parser.OCR.Languages = ""
	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "ocr commands and languages") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestDefaultConfigIncludesLocalDocumentAndImageConverters(t *testing.T) {
	cfg := config.DefaultConfig()
	if cfg.Platform.Parser.LegacyOffice.LibreOfficePath != "soffice" ||
		cfg.Platform.Parser.OCR.RSVGConvertPath != "rsvg-convert" ||
		cfg.Platform.Parser.OCR.AVIFDecPath != "avifdec" {
		t.Fatalf("parser converter defaults = %#v", cfg.Platform.Parser)
	}
}

func TestValidateRejectsMissingLegacyOfficeCommand(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Platform.Parser.LegacyOffice.LibreOfficePath = ""
	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "legacyOffice.libreOfficePath") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsMissingImageConvertersWhenOCREnabled(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Platform.Parser.OCR.Enabled = true
	cfg.Platform.Parser.OCR.RSVGConvertPath = ""
	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "ocr commands and languages") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("unknown: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil {
		t.Fatal("Load() error = nil, want strict YAML error")
	}
}

func TestLoadTaskEngineKeepsContextIndependentAndReadsGatewayOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := []byte(`
server:
  addr: 127.0.0.1:19000
runtime:
  env: test
  shutdownTimeout: 5s
modules:
  context:
    enabled: false
  taskEngine:
    enabled: true
    backend:
      baseUrl: http://backend.test
      timeout: 3s
      headers:
        X-Service-Token: backend-token
    openai:
      apiKey: test-key
      baseUrl: http://openai-gateway.test/v1
      model: test-model
      useResponseApi: true
      responseFormat: none
      timeout: 5s
      maxOutputTokens: 0
      headers:
        X-Gateway-Route: task-engine
    consumer:
      enabled: false
    workers:
      concurrency: 2
    aiCooldown: 30m
    schedule:
      timezone: Asia/Shanghai
      hour: 8
      minute: 30
      pageSize: 100
      executionTimeout: 45m
      lockKey: task-engine:test:daily-scan
      lockLeaseDuration: 3m
      lockRenewInterval: 30s
platform:
  redis:
    enabled: true
    addr: redis.test:6379
`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Modules.Context.Enabled || !cfg.Modules.TaskEngine.Enabled || cfg.Modules.TaskEngine.OpenAI.BaseURL != "http://openai-gateway.test/v1" || !cfg.Modules.TaskEngine.OpenAI.UseResponseAPI || cfg.Modules.TaskEngine.OpenAI.ResponseFormat != "none" || cfg.Modules.TaskEngine.OpenAI.MaxOutputTokens != 0 || cfg.Modules.TaskEngine.OpenAI.Headers["X-Gateway-Route"] != "task-engine" || cfg.Modules.TaskEngine.Schedule.Minute != 30 || cfg.Modules.TaskEngine.Schedule.ExecutionTimeout != "45m" || cfg.Modules.TaskEngine.Schedule.LockKey != "task-engine:test:daily-scan" {
		t.Fatalf("modules = %#v", cfg.Modules)
	}
	delete(cfg.Modules.TaskEngine.Backend.Headers, "X-Service-Token")
	if err := config.Validate(cfg); err == nil || !strings.Contains(err.Error(), "X-Service-Token") {
		t.Fatalf("missing Backend service identity error = %v", err)
	}
}

func TestValidateRejectsInvalidTaskEngineScheduleMinute(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Modules.TaskEngine.Enabled = true
	cfg.Modules.TaskEngine.Backend.BaseURL = "http://backend.test"
	cfg.Modules.TaskEngine.Backend.Headers["X-Service-Token"] = "backend-token"
	cfg.Modules.TaskEngine.OpenAI.APIKey = "test-key"
	cfg.Modules.TaskEngine.OpenAI.Model = "test-model"
	cfg.Modules.TaskEngine.Schedule.Minute = 60

	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "minute") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsUnknownTaskEngineResponseFormat(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Modules.TaskEngine.Enabled = true
	cfg.Modules.TaskEngine.Backend.BaseURL = "http://backend.test"
	cfg.Modules.TaskEngine.Backend.Headers["X-Service-Token"] = "backend-token"
	cfg.Modules.TaskEngine.OpenAI.APIKey = "test-key"
	cfg.Modules.TaskEngine.OpenAI.Model = "test-model"
	cfg.Modules.TaskEngine.OpenAI.ResponseFormat = "xml"

	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "responseFormat") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateAllowsProtectedManualConsumerInDev(t *testing.T) {
	cfg := validManualConsumerConfig()
	if err := config.Validate(cfg); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsManualConsumerInProduction(t *testing.T) {
	cfg := validManualConsumerConfig()
	cfg.Runtime.Env = "production"
	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "only be enabled") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRequiresManualConsumerToken(t *testing.T) {
	cfg := validManualConsumerConfig()
	cfg.Server.ManualConsume.Token = ""
	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "token is required") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateAllowsPersistedBackfillJobs(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Server.BackfillJobs.Enabled = true
	cfg.Server.BackfillJobs.Token = "admin-token"
	cfg.Platform.Mongo.Enabled = true
	cfg.Platform.Mongo.URI = "mongodb://127.0.0.1:27017"
	cfg.Modules.Context.Features.HistoricalWorker = true
	if err := config.Validate(cfg); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsBackfillJobsWithoutWorkerFeature(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Server.BackfillJobs.Enabled = true
	cfg.Server.BackfillJobs.Token = "admin-token"
	cfg.Platform.Mongo.Enabled = true
	err := config.Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "historicalWorker") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func validManualConsumerConfig() config.Config {
	cfg := config.DefaultConfig()
	cfg.Runtime.Env = "dev"
	cfg.Server.ManualConsume.Enabled = true
	cfg.Server.ManualConsume.Token = "dev-test-token"
	cfg.Platform.Kafka.Enabled = true
	cfg.Platform.Kafka.Brokers = []string{"127.0.0.1:9092"}
	cfg.Modules.Context.Consumer.Enabled = true
	cfg.Modules.Context.Consumer.Driver = "kafka"
	cfg.Modules.Context.Consumer.FileTopic = "main"
	cfg.Modules.Context.Consumer.FileRetryTopic = "retry"
	cfg.Modules.Context.Consumer.DLQTopic = "dlq"
	cfg.Modules.Context.Consumer.FileGroup = "main-group"
	cfg.Modules.Context.Features.FileConsumer = true
	return cfg
}
