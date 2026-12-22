package adapter

import (
	"context"
	"os"
	"testing"
)

func TestFindCodexThreadByTaskID(t *testing.T) {
	threads := []codexThreadSummary{
		{ID: "thread-new", Preview: "unrelated", CreatedAt: 20},
		{ID: "thread-task", Preview: "Codrive task task-123 execution", CreatedAt: 10},
	}
	if got := findCodexThreadByTaskID(threads, "task-123"); got != "thread-task" {
		t.Fatalf("thread ID = %q, want thread-task", got)
	}
}

func TestResolveCodexThreadIntegration(t *testing.T) {
	taskID := os.Getenv("CODEX_INTEGRATION_TASK_ID")
	if taskID == "" {
		t.Skip("CODEX_INTEGRATION_TASK_ID is not set")
	}
	sessionID, err := resolveCodexThread(context.Background(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if sessionID == "" {
		t.Fatal("resolved session ID is empty")
	}
	if err := validateCodexThread(context.Background(), sessionID); err != nil {
		t.Fatalf("resolved Codex thread failed thread/read validation: %v", err)
	}
	t.Logf("resolved task %s to Codex thread %s", taskID, sessionID)
}

func TestValidateCodexThreadIntegration(t *testing.T) {
	sessionID := os.Getenv("CODEX_INTEGRATION_SESSION_ID")
	if sessionID == "" {
		t.Skip("CODEX_INTEGRATION_SESSION_ID is not set")
	}
	if err := validateCodexThread(context.Background(), sessionID); err != nil {
		t.Fatal(err)
	}
}
