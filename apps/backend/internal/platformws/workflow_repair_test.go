package platformws

import (
	"context"
	"errors"
	"testing"
)

func TestWorkflowWorkerOnlyProjectsForms(t *testing.T) {
	calls := []string{}
	b := &SQLBackend{projectCompleted: func(context.Context) error { calls = append(calls, "project"); return nil }}
	if err := b.projectWorkflowResults(context.Background()); err != nil || len(calls) != 1 || calls[0] != "project" {
		t.Fatal(calls, err)
	}
	calls = nil
	b.projectCompleted = func(context.Context) error { return errors.New("database unavailable") }
	if b.projectWorkflowResults(context.Background()) == nil || len(calls) != 0 {
		t.Fatal("repair ran after failed projection")
	}
}
