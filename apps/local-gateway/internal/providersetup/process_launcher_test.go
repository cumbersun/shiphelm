//go:build darwin

package providersetup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestNativeCursorCheckThroughEnvBashLauncher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cursor-agent")
	// Keep the same env -> bash -> exec pattern as the official launcher.
	launcher := "#!/usr/bin/env bash\n/bin/sleep 0.2\nexec /bin/sh \"$0.native\" \"$@\"\n"
	native := `#!/bin/sh
case "$*" in
  "--disable-auto-update --version") printf '2026.11.11-043ef28\n' ;;
  "--disable-auto-update status --format json")
    printf '%s\n' '{"status":"unauthenticated","isAuthenticated":false,"hasAccessToken":false,"hasRefreshToken":false}' ;;
  *) exit 2 ;;
esac
`
	for file, content := range map[string]string{path: launcher, path + ".native": native} {
		if err := os.WriteFile(file, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenStore(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	driver := NewNativeDriver(NativeConfig{Provider: "cursor", ResolveExisting: func(context.Context) (string, error) { return path, nil }})
	manager, err := New(Config{Scope: "launcher", Drivers: map[string]Driver{"cursor": driver}, Online: func() bool { return true }}, s)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	job, err := manager.Start("cursor", "check", "d69c925e-5692-46a5-a471-3f00bb2625e7")
	if err != nil {
		t.Fatal(err)
	}
	job = waitJob(t, manager, job.ID)
	if job.Status != "succeeded" {
		t.Fatalf("Cursor check through official launcher pattern: status=%s code=%s", job.Status, job.ErrorCode)
	}
	snapshot, err := manager.Snapshot("cursor")
	if err != nil || snapshot.Installation.State != "installed" || snapshot.Authentication.State != "login_required" {
		t.Fatalf("Cursor snapshot=%+v err=%v", snapshot, err)
	}
}

func journaledCommandContext(t *testing.T) (context.Context, *Store) {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return context.WithValue(ctx, processJournalKey{}, processJournal{store: s, scope: "launcher", job: "job", provider: "cursor"}), s
}

func TestJournaledCommandKeepsStdinOutputAndExitCode(t *testing.T) {
	ctx, s := journaledCommandContext(t)
	var output strings.Builder
	exit, err := runNativeCommand(ctx, NativeCommand{
		Binary: "/bin/sh",
		Args:   []string{"-c", `IFS= read -r request; printf 'stdout:%s\n' "$request"; printf 'stderr\n' >&2; exit 7`},
		Input:  "protocol request\n",
		OnLine: func(line string, _ io.Writer) bool { output.WriteString(line + "\n"); return false },
	})
	var exitError *exec.ExitError
	if exit != 7 || !errors.As(err, &exitError) || !strings.Contains(output.String(), "stdout:protocol request\n") || !strings.Contains(output.String(), "stderr\n") {
		t.Fatalf("exit=%d err=%v output=%q", exit, err, output.String())
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM setup_processes`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("completed command left ownership records: count=%d err=%v", count, err)
	}
}

func TestJournaledCommandDoesNotRunBeforeOwnershipIsDurable(t *testing.T) {
	ctx, s := journaledCommandContext(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "native-started")
	_, err := runNativeCommand(ctx, NativeCommand{
		Binary: "/bin/sh",
		Args:   []string{"-c", `printf started > "$1"`, "native", marker},
	})
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("CLI ran before its ownership could be recorded: %v", statErr)
	}
	if ErrorCode(err) != "local_store_unhealthy" {
		t.Fatalf("ownership write failure=%v", err)
	}
}

func TestRecoveryReapsOwnedCommandAfterLauncherExec(t *testing.T) {
	ctx, s := journaledCommandContext(t)
	ready := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		_, err := runNativeCommand(ctx, NativeCommand{
			Binary: "/bin/bash",
			Args:   []string{"-c", `/bin/sleep 0.1; exec /bin/sh -c 'echo $$; exec /bin/sleep 30'`},
			OnLine: func(line string, _ io.Writer) bool { pid, _ := strconv.Atoi(line); ready <- pid; return false },
		})
		done <- err
	}()
	var child int
	select {
	case child = <-ready:
	case err := <-done:
		t.Fatalf("command exited before launcher exec: %v", err)
	case <-ctx.Done():
		t.Fatal("command never reached native executable")
	}
	// Verify restart recovery still recognizes the group after the CLI execs.
	var record string
	if err := s.db.QueryRow(`SELECT data FROM setup_processes WHERE scope='launcher'`).Scan(&record); err != nil {
		t.Fatal(err)
	}
	var identity processIdentity
	if err := json.Unmarshal([]byte(record), &identity); err != nil || identity.PID <= 0 {
		t.Fatalf("invalid ownership record: %v", err)
	}
	blocked, err := s.recoverProcesses("launcher")
	if err != nil || len(blocked) != 0 {
		t.Fatalf("owned command became unrecognizable after exec: blocked=%v err=%v", blocked, err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("recovered native command was not terminated")
		}
	case <-ctx.Done():
		t.Fatal("recovery did not reap command")
	}
	deadline := time.Now().Add(time.Second)
	for syscall.Kill(child, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(child, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("native child survived recovery: %v", err)
	}
}
