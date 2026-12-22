package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
)

// A picker grant authorizes one file, never its siblings or the containing directory.
func (s *Store) BindSelectedFile(ctx context.Context, path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not regular file")
	}
	ref := "file_" + uuid.NewString()
	err = s.write(ctx, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, `INSERT INTO selected_document_files(file_ref,path) VALUES (?,?)`, ref, real)
		return e
	})
	return ref, err
}
func (s *Store) ResolveDocumentWorkspace(ctx context.Context, ref, relative string) (WorkspaceBinding, error) {
	if !strings.HasPrefix(ref, "file_") {
		return s.ResolveWorkspace(ctx, ref)
	}
	var path string
	if err := s.db.QueryRowContext(ctx, `SELECT path FROM selected_document_files WHERE file_ref=?`, ref).Scan(&path); err != nil {
		return WorkspaceBinding{}, err
	}
	if relative != filepath.Base(path) {
		return WorkspaceBinding{}, errors.New("file not authorized")
	}
	// Resolve at use time as well: a replacement symlink must not redirect this grant.
	real, err := filepath.EvalSymlinks(path)
	if err == nil && real != path {
		return WorkspaceBinding{}, errors.New("file moved")
	}
	return WorkspaceBinding{WorkspaceRef: ref, Path: filepath.Dir(path), RealPath: filepath.Dir(path)}, nil
}
