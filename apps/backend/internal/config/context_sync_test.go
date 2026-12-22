package config

import (
	"testing"
)

func TestValidateContextSyncRequiresKafkaDestinationOnlyWhenEnabled(t *testing.T) {
	if err := (&Config{}).ValidateContextSync(); err != nil {
		t.Fatal(err)
	}
	for _, conf := range []ContextSyncConf{
		{Enabled: true, FileTopic: "context-file"},
		{Enabled: true, Brokers: []string{"127.0.0.1:9092"}},
		{Enabled: true, Brokers: []string{""}, FileTopic: "context-file"},
		{Enabled: true, Brokers: []string{"127.0.0.1:9092"}, FileTopic: "context-file"},
		{Enabled: true, Brokers: []string{"127.0.0.1:9092"}, FileTopic: "context-file", LeaseSeconds: 5, PublishTimeoutSeconds: 10},
	} {
		if err := (&Config{ContextSync: conf}).ValidateContextSync(); err == nil {
			t.Fatalf("configuration unexpectedly valid: %+v", conf)
		}
	}
	valid := &Config{
		Databases: map[string]PGConf{
			DefaultDBKey: {Sources: []PGSource{{Path: "127.0.0.1"}}},
		},
		ContextSync: ContextSyncConf{
			Enabled: true, Brokers: []string{"127.0.0.1:9092"}, FileTopic: "context-file",
		},
	}
	if err := valid.ValidateContextSync(); err != nil {
		t.Fatal(err)
	}
}

func TestContextSyncDefaults(t *testing.T) {
	c := &Config{ContextMCP: ContextMCPConf{NamespaceID: "default"}}
	if c.ContextSyncNamespaceID() != "default" || c.ContextSyncQueueSize() != 1024 || c.ContextSyncPollIntervalSeconds() != 2 ||
		c.ContextSyncBatchSize() != 50 || c.ContextSyncLeaseSeconds() != 60 ||
		c.ContextSyncPublishTimeoutSeconds() != 10 || c.ContextSyncRetryBaseSeconds() != 5 ||
		c.ContextSyncRetryMaxSeconds() != 300 {
		t.Fatalf("unexpected Context sync defaults: %+v", c.ContextSync)
	}
}
