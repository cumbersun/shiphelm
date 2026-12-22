package providersetup

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func TestSnapshotInvalidatesReplacedRuntimeWithoutRunningCLI(t *testing.T) {
	var calls atomic.Int32
	driver := nativeFixture(t, "claude", func(_ context.Context, command NativeCommand) (int, error) {
		calls.Add(1)
		if len(command.Args) == 1 {
			command.OnLine("2.1.322 (Claude Code)", io.Discard)
		} else {
			command.OnLine(`{"loggedIn":true,"authMethod":"claude.ai"}`, io.Discard)
		}
		return 0, nil
	})
	store, err := OpenStore(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err := New(Config{Scope: "binding", Drivers: map[string]Driver{"claude": driver}, Online: func() bool { return true }}, store)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	job, err := manager.Start("claude", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, manager, job.ID)
	runtime, err := manager.ResolveRuntime("claude")
	if err != nil {
		t.Fatal(err)
	}
	before, err := manager.Snapshot("claude")
	if err != nil || before.Readiness != "ready" {
		t.Fatalf("before=%+v err=%v", before, err)
	}
	if err = os.WriteFile(runtime.BinaryPath, []byte("#!/bin/sh\nexit 9\n# runtime changed\n"), 0700); err != nil {
		t.Fatal(err)
	}
	count := calls.Load()
	after, err := manager.Snapshot("claude")
	if err != nil || after.Readiness == "ready" || after.Authentication.State != "unknown" || after.ErrorCode != "runtime_changed" {
		t.Fatalf("stale runtime was ready: %+v %v", after, err)
	}
	if calls.Load() != count {
		t.Fatal("reading a snapshot invoked the CLI")
	}
}
