package logic

import (
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func TestAbeeTodoFormalWorkerConfigFailsClosed(t *testing.T) {
	valid := config.LarkAbeeConf{TodoBatchTestStart: "2026-11-06T10:00:00+08:00", TodoBatchTestEnd: "2026-11-06T12:00:00+08:00", TodoEnabled: true, TodoContractDigest: strings.Repeat("a", 64)}
	if got, err := abeeTodoFormalWorkerConfig("test", "cli_abee_dev", valid); err != nil || got != 10*time.Minute {
		t.Fatalf("valid formal config freshness=%v err=%v", got, err)
	}
	tests := []struct {
		name        string
		environment string
		appID       string
		change      func(*config.LarkAbeeConf)
	}{
		{"disabled", "test", "cli_abee_dev", func(c *config.LarkAbeeConf) { c.TodoEnabled = false }},
		{"debug overlap", "test", "cli_abee_dev", func(c *config.LarkAbeeConf) { c.TodoDebugEnabled = true }},
		{"no environment", "", "cli_abee_dev", nil},
		{"no app", "test", "", nil},
		{"no contract", "test", "cli_abee_dev", func(c *config.LarkAbeeConf) { c.TodoContractDigest = "" }},
		{"bad contract", "test", "cli_abee_dev", func(c *config.LarkAbeeConf) { c.TodoContractDigest = strings.Repeat("G", 64) }},
		{"bad refresh", "test", "cli_abee_dev", func(c *config.LarkAbeeConf) { c.TodoMembershipRefreshMinutes = 61 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conf := valid
			if test.change != nil {
				test.change(&conf)
			}
			if _, err := abeeTodoFormalWorkerConfig(test.environment, test.appID, conf); err == nil {
				t.Fatal("unsafe formal worker configuration was accepted")
			}
		})
	}
}

func TestAbeeTodoConfiguredGroupConcurrency(t *testing.T) {
	for _, n := range []int{1, 2, 10, 30, 64} {
		got, e := abeeTodoGroupConcurrency(config.LarkAbeeConf{TodoGroupConcurrency: n})
		if e != nil || got != n {
			t.Fatalf("concurrency %d: %d %v", n, got, e)
		}
	}
	for _, n := range []int{-1, 65, 1000} {
		if _, e := abeeTodoGroupConcurrency(config.LarkAbeeConf{TodoGroupConcurrency: n}); e == nil {
			t.Fatalf("unbounded concurrency %d accepted", n)
		}
	}
	if n, e := abeeTodoGroupConcurrency(config.LarkAbeeConf{}); e != nil || n != 2 {
		t.Fatalf("legacy config must remain two workers: %d %v", n, e)
	}
}
