package config

import (
	"testing"
	"time"
)

func TestTaskProgressDailyScanTriggerTimeoutIsShort(t *testing.T) {
	if got := (&Config{}).TaskProgressDailyScanTriggerTimeout(); got != 10*time.Second {
		t.Fatalf("default timeout = %s", got)
	}
	config := &Config{TaskProgress: TaskProgressConf{DailyScanTriggerTimeoutSeconds: 5}}
	if got := config.TaskProgressDailyScanTriggerTimeout(); got != 5*time.Second {
		t.Fatalf("configured timeout = %s", got)
	}
}

func TestValidateTaskProgressIsOptionalAndRequiresDestination(t *testing.T) {
	t.Parallel()
	if err := (&Config{}).ValidateTaskProgress(); err != nil {
		t.Fatalf("disabled TaskProgress error = %v", err)
	}
	config := &Config{TaskProgress: TaskProgressConf{Enabled: true}}
	if err := config.ValidateTaskProgress(); err == nil {
		t.Fatal("expected incomplete TaskProgress destination error")
	}
}

func TestValidateTaskProgressRequiresServiceIdentity(t *testing.T) {
	config := &Config{
		TaskProgress: TaskProgressConf{Enabled: true, Brokers: []string{"kafka:9092"}, Topic: "task-progress"},
		Databases: map[string]PGConf{
			DefaultDBKey: {Sources: []PGSource{{Path: "127.0.0.1"}}},
		},
	}
	if err := config.ValidateTaskProgress(); err == nil {
		t.Fatal("expected missing service token error")
	}
	config.TaskProgress.ServiceToken = "service-token"
	if err := config.ValidateTaskProgress(); err != nil {
		t.Fatalf("configured TaskProgress error = %v", err)
	}
}

func TestBugProgressRequiresIndependentTopic(t *testing.T) {
	c := &Config{TaskProgress: TaskProgressConf{BugEnabled: true, Brokers: []string{"kafka:9092"}, ServiceToken: "token"}, Databases: map[string]PGConf{DefaultDBKey: {Sources: []PGSource{{Path: "test-db"}}}}}
	if err := c.ValidateTaskProgress(); err == nil {
		t.Fatal("Bug enabled without topic")
	}
	c.TaskProgress.BugTopic = "bug-progress"
	if err := c.ValidateTaskProgress(); err != nil {
		t.Fatal(err)
	}
	c.TaskProgress.Enabled = true
	c.TaskProgress.Topic = "bug-progress"
	if err := c.ValidateTaskProgress(); err == nil {
		t.Fatal("Bug topic must not reach old strict decoder")
	}
}

func TestBugProjectionAndAbeeValidateTheirOwnDependencies(t *testing.T) {
	c := &Config{TaskProgress: TaskProgressConf{RecommendationEnabled: true}}
	if err := c.ValidateTaskProgress(); err == nil {
		t.Fatal("recommendation needs the default database even when publishers are disabled")
	}
	c.Databases = map[string]PGConf{DefaultDBKey: {Sources: []PGSource{{Path: "test-db"}}}}
	if err := c.ValidateTaskProgress(); err != nil {
		t.Fatalf("read-only recommendation should not require Kafka: %v", err)
	}
	c.TaskProgress.RecommendationEnabled, c.TaskProgress.BugAbeeEnabled = false, true
	if err := c.ValidateTaskProgress(); err == nil {
		t.Fatal("Bug Abee needs MongoDB")
	}
	c.Mongo = MongoConf{Enabled: true, URI: "mongodb://example.invalid:27017"}
	if err := c.ValidateTaskProgress(); err != nil {
		t.Fatalf("Abee should be independently restartable without Kafka: %v", err)
	}
	c.Databases = nil
	if err := c.ValidateTaskProgress(); err == nil {
		t.Fatal("Abee needs PostgreSQL outbox even with MongoDB configured")
	}
}
