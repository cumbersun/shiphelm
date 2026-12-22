package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

func validateBugProgress(cfg Config) error {
	c := cfg.Modules.BugProgress
	if !c.Enabled {
		return nil
	}
	if strings.TrimSpace(cfg.Platform.Postgres.SourceDSN) == "" {
		return fmt.Errorf("BugProgress requires PostgreSQL sourceDsn")
	}
	if !cfg.Platform.Redis.Enabled {
		return fmt.Errorf("BugProgress requires Redis for its independent scan lock")
	}
	// Connection settings are shared even when the task worker is disabled.
	backend := cfg.Modules.TaskEngine.Backend
	u, err := url.Parse(backend.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("modules.taskEngine.backend.baseUrl must be an absolute HTTP URL when BugProgress is enabled")
	}
	if headerValue(backend.Headers, "X-Service-Token") == "" {
		return fmt.Errorf("modules.taskEngine.backend.headers.X-Service-Token is required when BugProgress is enabled")
	}
	if d, err := time.ParseDuration(backend.Timeout); err != nil || d <= 0 || d > 30*time.Second {
		return fmt.Errorf("modules.taskEngine.backend.timeout must be positive and at most 30s when BugProgress is enabled")
	}
	if c.Workers.Concurrency < 1 {
		return fmt.Errorf("modules.bugProgress.workers.concurrency must be positive")
	}
	if c.PageSize < 1 || c.PageSize > 1000 {
		return fmt.Errorf("modules.bugProgress.pageSize must be between 1 and 1000")
	}
	key := strings.TrimSpace(c.ScanLockKey)
	if key == "" || key == cfg.Modules.TaskEngine.Schedule.LockKey || key == cfg.Modules.TaskEngine.AIConcurrency.RedisKey {
		return fmt.Errorf("modules.bugProgress.scanLockKey must be independent")
	}
	if c.Consumer.Enabled {
		if !cfg.Platform.Kafka.Enabled || c.Consumer.Driver != "kafka" {
			return fmt.Errorf("BugProgress consumer requires platform Kafka")
		}
		old := cfg.Modules.TaskEngine.Consumer
		if strings.TrimSpace(c.Consumer.Topic) == "" || strings.TrimSpace(c.Consumer.Group) == "" || strings.TrimSpace(c.Consumer.DLQTopic) == "" || c.Consumer.Topic == c.Consumer.DLQTopic || c.Consumer.Group == old.Group {
			return fmt.Errorf("BugProgress requires independent topic, group and dlqTopic")
		}
		for _, topic := range []string{c.Consumer.Topic, c.Consumer.DLQTopic} {
			if topic == old.Topic || topic == old.DLQTopic {
				return fmt.Errorf("BugProgress Kafka topics must be independent from TaskEngine")
			}
		}
	}
	return nil
}
