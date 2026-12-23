//go:build darwin

package providersetup

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"
)

// This opt-in check runs only --version and native authentication status. It
// does not open a browser, log in, install anything globally, or invoke a model.
func TestNativeArtifactsReadOnly(t *testing.T) {
	root := os.Getenv("CODRIVER_SETUP_SMOKE_ROOT")
	if root == "" || runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("requires downloaded official macOS arm64 artifacts")
	}
	for name, relative := range map[string]string{"codex": "codex-unpacked/bin/codex", "cursor": "cursor-unpacked/dist-package/cursor-agent", "claude": "claude"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(root, relative)
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
			configDir := t.TempDir()
			driver := NewNativeDriver(NativeConfig{Provider: name, ResolveExisting: func(context.Context) (string, error) { return path, nil }, PrepareRuntime: func(_ context.Context, r Runtime) (Runtime, error) { r.ConfigDir = configDir; return r, nil }})
			store, err := OpenStore(filepath.Join(t.TempDir(), "setup.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			manager, err := New(Config{Scope: "smoke", Drivers: map[string]Driver{name: driver}, Online: func() bool { return true }, CheckTimeout: 30 * time.Second}, store)
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			job, err := manager.Start(name, "check", uuid.NewString())
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(35 * time.Second)
			for !job.Terminal() && time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)
				job, err = manager.Job(job.ID)
				if err != nil {
					t.Fatal(err)
				}
			}
			if job.Status != "succeeded" {
				t.Fatalf("native check status=%s code=%s", job.Status, job.ErrorCode)
			}
			snapshot, err := manager.Snapshot(name)
			if err != nil || snapshot.Installation.State != "installed" || snapshot.Authentication.State == "unknown" {
				t.Fatalf("native snapshot state=%s auth=%s err=%v", snapshot.Installation.State, snapshot.Authentication.State, err)
			}
		})
	}
}
