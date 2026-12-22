package providersetup

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOfficialInstallDiscoversNewExecutableAndActualVersion(t *testing.T) {
	dir := t.TempDir()
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldPath, newPath := filepath.Join(dir, "old-codex"), filepath.Join(dir, "codex")
	calls := 0
	driver := NewNativeDriver(NativeConfig{Provider: "codex", Installer: &Installer{Run: func(context.Context, NativeCommand) (int, error) {
		calls++
		return 0, os.WriteFile(newPath, []byte("#!/bin/sh\nexit 0\n"), 0700)
	}}, ResolveExisting: func(context.Context) (string, error) { return oldPath, nil }, ResolveInstalled: func(context.Context) (string, error) { return newPath, nil }, PrepareRuntime: func(_ context.Context, r Runtime) (Runtime, error) { r.ConfigDir = "/binding/codex"; return r, nil }, Run: func(_ context.Context, c NativeCommand) (int, error) {
		if c.Binary != newPath {
			t.Fatalf("selected unexpected executable %s", c.Binary)
		}
		c.OnLine("codex-cli 0.168.1", io.Discard)
		return 0, nil
	}})
	r, err := driver.Install(context.Background(), func(string, *AuthorizationPrompt) {})
	if err != nil || calls != 1 || r.BinaryPath != newPath || r.Version != "0.168.1" || r.Source != "official_installer" || r.ConfigDir != "/binding/codex" {
		t.Fatalf("installed runtime=%+v calls=%d err=%v", r, calls, err)
	}
}

func TestDiscoverAcceptsCompatibleOfficialVersionsAndStoresActualVersion(t *testing.T) {
	for _, test := range []struct {
		name, output, version string
		compatible            bool
	}{
		{"codex", "codex-cli 0.167.0", "0.167.0", true},
		{"codex", "codex-cli 0.168.1", "0.168.1", true},
		{"codex", "codex-cli 0.166.9", "", false},
		{"claude", "2.2.0 (Claude Code)", "2.2.0", true},
		{"cursor", "2026.11.12-newbuild", "2026.11.12-newbuild", true},
		{"cursor", "2026.11.10-oldbuild", "", false},
		{"codex", "unrecognized CLI output", "", false},
	} {
		t.Run(test.name+test.output, func(t *testing.T) {
			d := nativeFixture(t, test.name, func(_ context.Context, c NativeCommand) (int, error) {
				c.OnLine(test.output, io.Discard)
				return 0, nil
			})
			r, err := d.Discover(context.Background(), Runtime{})
			if test.compatible {
				if err != nil || r.Version != test.version {
					t.Fatalf("actual version=%+v err=%v", r, err)
				}
			} else if ErrorCode(err) != "unsupported_cli_version" {
				t.Fatalf("incompatible CLI accepted: %+v %v", r, err)
			}
		})
	}
}

func TestOfficialInstallRequiresAnExecutableAfterScriptSuccess(t *testing.T) {
	d := NewNativeDriver(NativeConfig{Provider: "codex", Installer: &Installer{Run: func(context.Context, NativeCommand) (int, error) { return 0, nil }}, ResolveInstalled: func(context.Context) (string, error) { return "", os.ErrNotExist }})
	if _, err := d.Install(context.Background(), func(string, *AuthorizationPrompt) {}); ErrorCode(err) != "installation_not_found" {
		t.Fatalf("script exit 0 was mistaken for install success: %v", err)
	}
}

func TestOfficialRuntimeRechecksInstallerSelection(t *testing.T) {
	dir := t.TempDir()
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldPath, newPath := filepath.Join(dir, "old"), filepath.Join(dir, "new")
	for _, path := range []string{oldPath, newPath} {
		if err = os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	d := NewNativeDriver(NativeConfig{Provider: "codex", ResolveInstalled: func(context.Context) (string, error) { return newPath, nil }, Run: func(_ context.Context, c NativeCommand) (int, error) {
		if c.Binary != newPath {
			t.Fatal("old installer-selected path reused")
		}
		c.OnLine("codex-cli 0.168.1", io.Discard)
		return 0, nil
	}})
	r, err := d.Discover(context.Background(), Runtime{BinaryPath: oldPath, Source: "official_installer", AuthStrategy: "managed"})
	if err != nil || r.BinaryPath != newPath || r.Source != "official_installer" || r.AuthStrategy != "managed" {
		t.Fatalf("installer selection not refreshed: %+v %v", r, err)
	}
}
