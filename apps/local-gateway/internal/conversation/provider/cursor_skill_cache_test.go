package provider

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestCursorSkillCacheIndependentOfCodex(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(func() {
		filepath.Walk(home, func(p string, info os.FileInfo, err error) error {
			if err == nil && info.IsDir() {
				os.Chmod(p, 0700)
			}
			return nil
		})
	})
	var body bytes.Buffer
	z := zip.NewWriter(&body)
	f, _ := z.Create("SKILL.md")
	f.Write([]byte("---\nname: demo\ndescription: test\n---\nInstructions"))
	z.Close()
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write(body.Bytes()) }))
	defer srv.Close()
	old := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = old }()
	adapter, err := NewScopedCursorAdapter(home, "backend", "user", "gateway")
	if err != nil {
		t.Fatal(err)
	}
	installer, ok := adapter.(interface {
		InstallSkill(context.Context, protocol.SkillRef, string) (SkillInput, error)
	})
	if !ok {
		t.Fatal("Cursor has no independent skill installer")
	}
	ref := protocol.SkillRef{SkillID: "skill", Version: "1", Digest: fmt.Sprintf("%x", sha256.Sum256(body.Bytes())), Source: "platform", PackageObjectID: "object"}
	for i := 0; i < 2; i++ {
		skill, err := installer.InstallSkill(context.Background(), ref, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(home, ".gcursor", scopeHash("backend\x00user\x00gateway"), "skill-cache") + string(os.PathSeparator)
		if !strings.HasPrefix(skill.Path, root) {
			t.Fatalf("wrong cache path: %s", skill.Path)
		}
		if _, err := os.ReadFile(skill.Path); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("package not reused: %d downloads", calls)
	}
	if _, err := os.Stat(filepath.Join(home, ".gcdx")); !os.IsNotExist(err) {
		t.Fatal("Cursor created Codex storage")
	}
}
