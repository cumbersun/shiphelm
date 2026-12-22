package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type failedSelectedRuntime struct {
	ProviderAdapter
	result RunResult
}

type emptySelectedResume struct{ ProviderAdapter }

func (emptySelectedResume) Start(context.Context, RunInput, EventSink) (ProcessHandle, error) {
	return ProcessHandle{}, errors.New("unexpected start")
}
func (emptySelectedResume) Resume(context.Context, RunInput, string, EventSink) (ProcessHandle, error) {
	return ProcessHandle{}, errors.New("missing session")
}

func TestSelectedRuntimePreservesEmptyResumeValidation(t *testing.T) {
	a := WithRuntimeSelection(Codex, emptySelectedResume{}, func() (RuntimeSelection, error) { return RuntimeSelection{}, nil })
	if _, err := a.Resume(context.Background(), RunInput{}, "", nil); err == nil || err.Error() != "missing session" {
		t.Fatalf("resume changed to a new start: %v", err)
	}
}

func (a failedSelectedRuntime) Start(context.Context, RunInput, EventSink) (ProcessHandle, error) {
	done := make(chan RunResult, 1)
	done <- a.result
	close(done)
	return ProcessHandle{Done: done}, nil
}
func (a failedSelectedRuntime) Resume(ctx context.Context, input RunInput, _ string, sink EventSink) (ProcessHandle, error) {
	return a.Start(ctx, input, sink)
}

func TestSelectedRuntimeFailureInvalidatesAuthWithoutChangingRunResult(t *testing.T) {
	for _, resume := range []bool{false, true} {
		var calls atomic.Int32
		failure := errors.New("provider diagnostic stays in the original Run")
		adapter := WithRuntimeSelection(Codex, failedSelectedRuntime{result: RunResult{Err: failure}}, func() (RuntimeSelection, error) { return RuntimeSelection{Invalidate: func() { calls.Add(1) }}, nil })
		var h ProcessHandle
		var err error
		if resume {
			h, err = adapter.Resume(context.Background(), RunInput{}, "session", nil)
		} else {
			h, err = adapter.Start(context.Background(), RunInput{}, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		result := <-h.Done
		if result.Err != failure || calls.Load() != 1 {
			t.Fatalf("result/invalidation changed: %v %d", result.Err, calls.Load())
		}
	}
}

func TestManagedCodexLoginOnlyUnlinksPersonalCredentialReference(t *testing.T) {
	source := t.TempDir()
	home := t.TempDir()
	if err := os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	personal := filepath.Join(source, "auth.json")
	if err := os.WriteFile(personal, []byte("personal-credential-unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(personal, filepath.Join(home, "auth.json")); err != nil {
		t.Fatal(err)
	}
	if err := BeginManagedCodexLogin(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(home, "auth.json")); !os.IsNotExist(err) {
		t.Fatal("personal symlink remains")
	}
	if err := refreshScopedCodexConfig(home, source); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(home, "auth.json")); !os.IsNotExist(err) {
		t.Fatal("personal login was resynchronized")
	}
	got, _ := os.ReadFile(personal)
	if string(got) != "personal-credential-unchanged" {
		t.Fatal("personal credentials changed")
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte("managed-login"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := BeginManagedCodexLogin(home); err != nil {
		t.Fatal(err)
	}
	if err := refreshScopedCodexConfig(home, source); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(home, "auth.json"))
	if string(got) != "managed-login" {
		t.Fatal("managed credentials replaced")
	}
	config, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	if !strings.Contains(string(config), "cli_auth_credentials_store = 'file'") {
		t.Fatalf("native credential store not fixed: %s", config)
	}
}

func TestSelectedRuntimeProbeUsesExactExecutableAndEnvironment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "selected")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$CODEX_HOME\" = \"/selected/scope\" ] || exit 9\nprintf 'codex-cli 0.167.0\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	a, err := NewAdapter(Codex)
	if err != nil {
		t.Fatal(err)
	}
	a = WithRuntimeSelection(Codex, a, func() (RuntimeSelection, error) {
		return RuntimeSelection{Binary: path, Env: []string{"CODEX_HOME=/selected/scope"}}, nil
	})
	cap, err := a.Probe(context.Background())
	if err != nil || !cap.Installed || cap.Version != "codex-cli 0.167.0" {
		t.Fatalf("probe=%+v err=%v", cap, err)
	}
}

func TestOfficialSetupDiscoversUserBinWithoutShellPathChanges(t *testing.T) {
	for _, name := range []Name{Codex, Cursor, Claude} {
		t.Run(string(name), func(t *testing.T) {
			home := t.TempDir()
			spec, _ := Spec(name)
			path := filepath.Join(home, ".local", "bin", spec.Binary)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
				t.Fatal(err)
			}
			expected, err := filepath.EvalSymlinks(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", "")
			got, err := resolveInstalledSetupExecutable(context.Background(), name, home)
			if err != nil || got != expected {
				t.Fatalf("official executable not found without PATH: %s %v", got, err)
			}
		})
	}
}

func TestOfficialSetupRespectsCodexInstallerDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_INSTALL_DIR", dir)
	expected, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveInstalledSetupExecutable(context.Background(), Codex, t.TempDir())
	if err != nil || got != expected {
		t.Fatalf("custom official install directory ignored: %s %v", got, err)
	}
}
