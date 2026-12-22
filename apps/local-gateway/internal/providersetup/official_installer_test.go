package providersetup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestInstallerExecutesRequestedOfficialCommands(t *testing.T) {
	for name, command := range map[string]string{
		"cursor": "curl https://cursor.com/install -fsS | bash",
		"claude": "curl -fsSL https://claude.ai/install.sh | bash",
		"codex":  "curl -fsSL https://chatgpt.com/codex/install.sh | sh",
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			installer := &Installer{Run: func(_ context.Context, got NativeCommand) (int, error) {
				calls++
				if got.Binary != "/bin/bash" || !reflect.DeepEqual(got.Args, []string{"-o", "pipefail", "-c", command}) {
					t.Fatalf("wrong install invocation: %s %v", got.Binary, got.Args)
				}
				return 0, nil
			}}
			phase := ""
			if err := installer.Install(context.Background(), name, func(p string, _ *AuthorizationPrompt) { phase = p }); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || phase != "installing" {
				t.Fatalf("install not completed: calls=%d phase=%s", calls, phase)
			}
		})
	}
}

func TestCancellingOfficialInstallReapsPipelineChildren(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "installer-pid")
	t.Setenv("REQ11108_INSTALL_PID", pidFile)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	fakeCurl := "#!/bin/sh\nprintf '%s\\n' 'echo $$ > \"$REQ11108_INSTALL_PID\"' 'sleep 30 & wait'\n"
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(fakeCurl), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- (&Installer{}).Install(ctx, "codex", func(string, *AuthorizationPrompt) {}) }()
	var pid int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 0 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("installer script did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("installer pipeline did not cancel")
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("installer shell still running after cancellation")
}

func TestInstallerRejectsUnknownProviderAndSanitizesFailures(t *testing.T) {
	called := false
	i := &Installer{Run: func(context.Context, NativeCommand) (int, error) { called = true; return 0, nil }}
	if err := i.Install(context.Background(), "codex; touch unexpected", func(string, *AuthorizationPrompt) {}); ErrorCode(err) != "unsupported_provider" || called {
		t.Fatalf("untrusted command reached shell: %v", err)
	}
	for _, test := range []struct {
		exit int
		err  error
	}{{1, nil}, {-1, errors.New("raw installer secret")}} {
		i.Run = func(context.Context, NativeCommand) (int, error) { return test.exit, test.err }
		if err := i.Install(context.Background(), "codex", func(string, *AuthorizationPrompt) {}); ErrorCode(err) != "install_failed" || strings.Contains(err.Error(), "secret") {
			t.Fatalf("failure mapping=%v", err)
		}
	}
}

func TestInstallerDetectsFailedCurlEvenWhenShellExitsSuccessfully(t *testing.T) {
	dir := t.TempDir()
	// Run the real shell pipeline with a fake at its network boundary.
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte("#!/bin/sh\nexit 22\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := (&Installer{}).Install(context.Background(), "codex", func(string, *AuthorizationPrompt) {}); ErrorCode(err) != "install_failed" {
		t.Fatalf("failed download looked successful: %v", err)
	}
}

func TestInstallerRunsDownloadedScriptAndHonorsCancellation(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "installed")
	t.Setenv("REQ11108_INSTALL_MARKER", marker)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	fakeCurl := "#!/bin/sh\nprintf '%s\\n' 'printf installed > \"$REQ11108_INSTALL_MARKER\"'\n"
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(fakeCurl), 0700); err != nil {
		t.Fatal(err)
	}
	if err := (&Installer{}).Install(context.Background(), "codex", func(string, *AuthorizationPrompt) {}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "installed" {
		t.Fatal("downloaded script did not execute")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	i := &Installer{Run: func(context.Context, NativeCommand) (int, error) { called = true; return 0, nil }}
	if err := i.Install(ctx, "codex", func(string, *AuthorizationPrompt) {}); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("cancelled install started: %v", err)
	}
	i.Run = func(ctx context.Context, _ NativeCommand) (int, error) { cancel(); return -1, ctx.Err() }
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	if err := i.Install(ctx, "codex", func(string, *AuthorizationPrompt) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("running cancellation=%v", err)
	}
}
