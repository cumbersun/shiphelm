package browserws

import (
	"context"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestArtifactDownloadBinaryAndBoundaries(t *testing.T) {
	ctx := context.Background()
	root, outside := t.TempDir(), t.TempDir()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "download.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	binding, err := db.BindWorkspace(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"map.xmind": "PK\x00\xff", "report.zip": "PK\x00\xff", "IMAGES.ZIP": "PK\x00\xff", ".env.zip": "secret", "page.html": "<script>alert(1)</script>", "code.go": "package main", ".env.md": "secret"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	large, err := os.Create(filepath.Join(root, "large.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate((100 << 20) + 1); err != nil {
		t.Fatal(err)
	}
	large.Close()
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "link.zip")); err != nil {
		t.Fatal(err)
	}
	handler := NewFiles(db, []string{"http://localhost:5173"}, root)
	t.Run("unbound directory", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/execution/v1/files/download?workspace_ref=wsref_unknown&path=report.zip", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", "http://localhost:5173")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 404 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	for _, tc := range []struct {
		path, origin string
		status       int
	}{{"report.zip", "http://localhost:5173", 200}, {"IMAGES.ZIP", "http://localhost:5173", 200}, {"large.zip", "http://localhost:5173", 413}, {".env.zip", "http://localhost:5173", 403}, {"link.zip", "http://localhost:5173", 403}, {"../report.zip", "http://localhost:5173", 403}, {"report.zip", "https://evil.example", 403}, {"map.xmind", "http://localhost:5173", 200}, {"page.html", "http://localhost:5173", 200}, {"code.go", "http://localhost:5173", 415}, {".env.md", "http://localhost:5173", 403}, {"../secret.md", "http://localhost:5173", 403}, {"link.md", "http://localhost:5173", 403}, {"map.xmind", "https://evil.example", 403}} {
		t.Run(tc.path+tc.origin, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/execution/v1/files/download?"+url.Values{"workspace_ref": {binding.WorkspaceRef}, "path": {tc.path}}.Encode(), nil)
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if tc.status == 200 && (rec.Header().Get("Content-Type") != "application/octet-stream" || rec.Header().Get("Content-Disposition") != "attachment" || rec.Header().Get("X-Content-Type-Options") != "nosniff") {
				t.Fatal(rec.Header())
			}
			if (tc.path == "map.xmind" || tc.path == "report.zip" || tc.path == "IMAGES.ZIP") && tc.status == 200 && rec.Body.String() != "PK\x00\xff" {
				t.Fatal("binary changed")
			}
		})
	}
}
