package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestResolveBoundFileDoesNotAuthorizeNewDirectories(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	binding, err := db.BindWorkspace(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	got, relative, err := db.ResolveBoundFile(ctx, filepath.Join(binding.RealPath, "docs", "a.md"))
	if err != nil || got.WorkspaceRef != binding.WorkspaceRef || relative != "docs/a.md" {
		t.Fatalf("%+v %s %v", got, relative, err)
	}
	if _, _, err := db.ResolveBoundFile(ctx, filepath.Join(t.TempDir(), "secret.md")); err == nil {
		t.Fatal("unbound directory authorized")
	}
	if _, _, err := db.ResolveBoundFile(ctx, "../secret.md"); err == nil {
		t.Fatal("relative absolute path accepted")
	}
}
