package skillcache

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func cacheRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				return os.Chmod(p, 0700)
			}
			return err
		})
	})
	return root
}

func archive(t *testing.T, extra string, mode os.FileMode) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("demo/SKILL.md")
	_, _ = f.Write([]byte("---\nname: demo\ndescription: Test skill\n---\nUse scripts/run.sh."))
	h := &zip.FileHeader{Name: extra, Method: zip.Deflate}
	h.SetMode(mode)
	f, err := z.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("echo hello"))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestConcurrentInstallReusesPackageAndDetectsMutation(t *testing.T) {
	body := archive(t, "demo/scripts/run.sh", 0700)
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); _, _ = w.Write(body) }))
	defer srv.Close()
	c := New(cacheRoot(t), srv.Client())
	ref := protocol.SkillRef{SkillID: "skill", Version: "1", Digest: fmt.Sprintf("%x", sha256.Sum256(body)), Source: "platform", PackageObjectID: "object"}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Install(context.Background(), ref, srv.URL); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("downloaded %d times", calls.Load())
	}
	installed, err := c.Install(context.Background(), ref, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(filepath.Dir(installed.Path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(filepath.Dir(installed.Path), "unexpected.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Install(context.Background(), ref, srv.URL); err == nil {
		t.Fatal("mutated cached package accepted")
	}
	if err = os.Remove(filepath.Join(filepath.Dir(installed.Path), "unexpected.txt")); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(installed.Path, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(installed.Path, []byte("modified instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Install(context.Background(), ref, srv.URL); err == nil {
		t.Fatal("modified cached instructions accepted")
	}
}

func TestLimitsAndCancelledInstall(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < maxEntries+1; i++ {
		if _, err := z.Create(fmt.Sprintf("demo/%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	z.Close()
	if err := extract(context.Background(), b.Bytes(), t.TempDir()); err == nil {
		t.Fatal("file limit ignored")
	}
	var oversized bytes.Buffer
	raw := zip.NewWriter(&oversized)
	if _, err := raw.CreateRaw(&zip.FileHeader{Name: "SKILL.md", UncompressedSize64: maxExpanded + 1}); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extract(context.Background(), oversized.Bytes(), t.TempDir()); err == nil {
		t.Fatal("expanded size limit ignored")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := extract(ctx, archive(t, "demo/script", 0600), t.TempDir()); err == nil {
		t.Fatal("cancel ignored")
	}
}

func TestInstallCompletePackageAndReuse(t *testing.T) {
	body := archive(t, "demo/scripts/run.sh", 0700)
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = w.Write(body) }))
	defer srv.Close()
	c := New(cacheRoot(t), srv.Client())
	ref := protocol.SkillRef{SkillID: "id", Version: "1", Digest: fmt.Sprintf("%x", sha256.Sum256(body)), Source: "platform", PackageObjectID: "object"}
	first, err := c.Install(context.Background(), ref, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Install(context.Background(), ref, srv.URL)
	if err != nil || first != second || calls != 1 {
		t.Fatalf("cache miss: %+v %+v %d %v", first, second, calls, err)
	}
	script, err := os.ReadFile(filepath.Join(filepath.Dir(first.Path), "scripts/run.sh"))
	if err != nil || string(script) != "echo hello" || first.Name != "demo" {
		t.Fatalf("package incomplete: %s %v", script, err)
	}
	for _, p := range []string{filepath.Dir(first.Path), first.Path, filepath.Join(filepath.Dir(first.Path), "scripts/run.sh")} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm()&0222 != 0 {
			t.Fatalf("shared package is writable: %s %v", p, err)
		}
	}
	ref.Version = "2"
	next, err := c.Install(context.Background(), ref, srv.URL)
	if err != nil || next.Path == first.Path || calls != 2 {
		t.Fatalf("version not isolated: %+v %v", next, err)
	}
}

func TestRejectUnsafePackages(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		mode       os.FileMode
	}{{"traversal", "../escape", 0600}, {"absolute", "/escape", 0600}, {"windows", `C:\escape`, 0600}, {"symlink", "demo/link", os.ModeSymlink | 0700}, {"duplicate", "demo/SKILL.md", 0600}} {
		t.Run(tc.name, func(t *testing.T) {
			body := archive(t, tc.path, tc.mode)
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
			defer srv.Close()
			root := t.TempDir()
			c := New(root, srv.Client())
			ref := protocol.SkillRef{SkillID: "id", Version: "1", Digest: fmt.Sprintf("%x", sha256.Sum256(body)), Source: "platform", PackageObjectID: "object"}
			if _, err := c.Install(context.Background(), ref, srv.URL); err == nil {
				t.Fatal("unsafe archive accepted")
			}
			entries, _ := os.ReadDir(root)
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".install-") {
					t.Fatal("temporary download retained")
				}
			}
		})
	}
}

func TestDigestAndCapacityFailures(t *testing.T) {
	body := archive(t, "demo/scripts/run.sh", 0600)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	c := New(t.TempDir(), srv.Client())
	ref := protocol.SkillRef{SkillID: "id", Version: "1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}
	if _, err := c.Install(context.Background(), ref, srv.URL); err == nil {
		t.Fatal("wrong digest accepted")
	}
	ref.Digest = fmt.Sprintf("%x", sha256.Sum256(body))
	c.maxBytes = 1
	if _, err := c.Install(context.Background(), ref, srv.URL); err == nil || !strings.Contains(err.Error(), "已满") {
		t.Fatalf("capacity ignored: %v", err)
	}
}
