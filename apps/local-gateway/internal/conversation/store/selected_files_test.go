package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSelectedFileGrantSurvivesRestartAndDoesNotGrantDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.md")
	os.WriteFile(path, []byte("doc"), 0600)
	dbpath := filepath.Join(t.TempDir(), "db")
	s, err := Open(ctx, dbpath)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.BindSelectedFile(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(ctx, dbpath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.ResolveDocumentWorkspace(ctx, ref, "doc.md"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ResolveDocumentWorkspace(ctx, ref, "sibling.md"); err == nil {
		t.Fatal("sibling allowed")
	}
	if _, err = s.ResolveWorkspace(ctx, ref); err == nil {
		t.Fatal("file grant became executable workspace")
	}
	other := filepath.Join(dir, "other.md")
	os.WriteFile(other, []byte("private"), 0600)
	os.Remove(path)
	os.Symlink(other, path)
	if _, err = s.ResolveDocumentWorkspace(ctx, ref, "doc.md"); err == nil {
		t.Fatal("symlink redirection allowed")
	}
}
