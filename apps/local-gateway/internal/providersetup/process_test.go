package providersetup

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestNativeCancellationReapsProcessGroup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		_, err := runNativeCommand(ctx, NativeCommand{Binary: "/bin/sh", Args: []string{"-c", "echo $$; sleep 30 & wait"}, OnLine: func(line string, _ io.Writer) bool { pid, _ := strconv.Atoi(line); started <- pid; return false }})
		done <- err
	}()
	var pid int
	select {
	case pid = <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("CLI did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CLI cancellation did not finish")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("CLI still alive: %v", err)
	}
}

func TestRecoveryNeverKillsProcessWithDifferentIdentity(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cmd := startRecoveryProcess(t)
	identity, err := inspectProcess(context.Background(), cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	identity.Identity = "sha256:" + strings.Repeat("0", 64)
	if err = s.recordProcess("scope", "job", "codex", identity); err != nil {
		t.Fatal(err)
	}
	blocked, err := s.recoverProcesses("scope")
	if err != nil || !blocked["codex"] {
		t.Fatalf("unverified live process should block provider: %v %v", blocked, err)
	}
	if err = syscall.Kill(cmd.Process.Pid, 0); err != nil {
		t.Fatal("unverified process was signalled")
	}
}

func startRecoveryProcess(t *testing.T) *exec.Cmd {
	t.Helper()
	path, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd
}

func TestRecoveryKillsOnlyMatchingOwnedProcessGroup(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cmd := startRecoveryProcess(t)
	identity, err := inspectProcess(context.Background(), cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordProcess("scope", "job", "codex", identity); err != nil {
		t.Fatal(err)
	}
	blocked, err := s.recoverProcesses("scope")
	if err != nil || len(blocked) != 0 {
		t.Fatalf("verified process recovery=%v %v", blocked, err)
	}
	if err = cmd.Wait(); err == nil {
		t.Fatal("owned old CLI was not terminated")
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM setup_processes`).Scan(&count); err != nil || count != 0 {
		t.Fatal("recovered process journal not cleared")
	}
}
