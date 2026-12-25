//go:build unix

package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxCredentialStoreSecretServiceAndRedaction(t *testing.T) {
	ctx := context.Background()
	entries := map[string][]byte{}
	var capturedArgs [][]string
	var logs []string

	store := &LinuxCredentialStore{
		BackendURL:  "https://shiphelm.example",
		FallbackDir: filepath.Join(t.TempDir(), "credentials"),
		Logf: func(format string, args ...any) {
			logs = append(logs, format)
		},
		hasDBus:  func() bool { return true },
		lookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
		runSecretTool: func(_ context.Context, _ string, stdin []byte, args ...string) ([]byte, error) {
			capturedArgs = append(capturedArgs, append([]string(nil), args...))
			account := ""
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "account" {
					account = args[i+1]
				}
			}
			switch args[0] {
			case "store":
				entries[account] = append([]byte(nil), stdin...)
				return nil, nil
			case "lookup":
				if v, ok := entries[account]; ok {
					return v, nil
				}
				return nil, ErrCredentialsNotFound
			case "clear":
				delete(entries, account)
				return nil, nil
			default:
				return nil, errors.New("unexpected subcommand")
			}
		},
	}

	creds := Credentials{
		BackendURL:  "https://shiphelm.example",
		UserID:      "user-1",
		GatewayID:   "gw-linux-1",
		DeviceToken: "super-secret-device-token-xyz",
	}
	if err := store.Save(ctx, creds); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	// Verify secret was NEVER passed in argv (only stdin).
	for _, argv := range capturedArgs {
		joined := strings.Join(argv, " ")
		if strings.Contains(joined, creds.DeviceToken) {
			t.Fatalf("device token leaked into secret-tool argv: %s", joined)
		}
	}
	got, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got != creds {
		t.Fatalf("got=%+v want=%+v", got, creds)
	}

	// Scope isolation: another backend must not see this credential.
	other := &LinuxCredentialStore{
		BackendURL:    "https://other.example",
		FallbackDir:   store.FallbackDir,
		hasDBus:       store.hasDBus,
		lookPath:      store.lookPath,
		runSecretTool: store.runSecretTool,
	}
	if _, err := other.Load(ctx); !errors.Is(err, ErrCredentialsNotFound) {
		t.Fatalf("expected ErrCredentialsNotFound for other backend, got %v", err)
	}

	// Forget clears the entry idempotently.
	if err := store.Forget(ctx); err != nil {
		t.Fatalf("Forget failed: %v", err)
	}
	if _, err := store.Load(ctx); !errors.Is(err, ErrCredentialsNotFound) {
		t.Fatalf("expected ErrCredentialsNotFound after Forget, got %v", err)
	}
	for _, line := range logs {
		if strings.Contains(line, creds.DeviceToken) {
			t.Fatalf("device token leaked into logs: %s", line)
		}
	}
}

func TestLinuxCredentialStoreFallbackFilePermissionsAndCleanup(t *testing.T) {
	ctx := context.Background()
	fallbackDir := filepath.Join(t.TempDir(), "credentials")
	var logs []string
	store := &LinuxCredentialStore{
		BackendURL:  "https://shiphelm.example",
		FallbackDir: fallbackDir,
		Logf: func(format string, args ...any) {
			logs = append(logs, format)
		},
		hasDBus: func() bool { return false },
	}

	creds := Credentials{
		BackendURL:  "https://shiphelm.example",
		UserID:      "user-1",
		GatewayID:   "gw-fallback-1",
		DeviceToken: "fallback-secret-token-987",
	}
	if err := store.Save(ctx, creds); err != nil {
		t.Fatalf("Save fallback failed: %v", err)
	}
	if len(logs) == 0 || !strings.Contains(strings.Join(logs, "\n"), "0600") {
		t.Fatalf("expected explicit fallback warning log, got %v", logs)
	}
	for _, line := range logs {
		if strings.Contains(line, creds.DeviceToken) {
			t.Fatalf("device token leaked into fallback warning: %s", line)
		}
	}

	// Verify directory 0700, file 0600, and no leftover temp files.
	dirInfo, err := os.Stat(fallbackDir)
	if err != nil || dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("expected 0700 dir, got err=%v mode=%v", err, dirInfo.Mode().Perm())
	}
	entries, err := os.ReadDir(fallbackDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected exactly 1 credential file (no leftover temp files), got entries=%d err=%v", len(entries), err)
	}
	filePath := filepath.Join(fallbackDir, entries[0].Name())
	fileInfo, err := os.Stat(filePath)
	if err != nil || fileInfo.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 file, got err=%v mode=%v", err, fileInfo.Mode().Perm())
	}

	got, err := store.Load(ctx)
	if err != nil || got != creds {
		t.Fatalf("Load fallback failed: got=%+v err=%v", got, err)
	}

	// Overly permissive file mode must be rejected fail-closed.
	if err := os.Chmod(filePath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx); err == nil || errors.Is(err, ErrCredentialsNotFound) {
		t.Fatalf("expected fail-closed error for 0644 credential file, got %v", err)
	}
	if err := os.Chmod(filePath, 0600); err != nil {
		t.Fatal(err)
	}

	// Forget deletes the fallback file cleanly.
	if err := store.Forget(ctx); err != nil {
		t.Fatalf("Forget fallback failed: %v", err)
	}
	if _, err := os.Stat(filePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected fallback file removed, got err=%v", err)
	}
}
