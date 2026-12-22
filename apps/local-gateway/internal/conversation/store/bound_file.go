package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// ResolveBoundFile only searches existing directory grants. It never binds a
// new directory; files/content performs its usual realpath and regular-file checks.
func (s *Store) ResolveBoundFile(ctx context.Context, path string) (WorkspaceBinding, string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.Contains(path, "\\") {
		return WorkspaceBinding{}, "", errors.New("invalid absolute path")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT workspace_ref,path,real_path,display_name FROM workspace_bindings ORDER BY length(real_path) DESC`)
	if err != nil {
		return WorkspaceBinding{}, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var binding WorkspaceBinding
		if err := rows.Scan(&binding.WorkspaceRef, &binding.Path, &binding.RealPath, &binding.DisplayName); err != nil {
			return binding, "", err
		}
		for _, root := range []string{binding.RealPath, binding.Path} {
			relative, err := filepath.Rel(root, path)
			if err == nil && relative != "." && filepath.IsLocal(relative) {
				return binding, relative, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return WorkspaceBinding{}, "", err
	}
	return WorkspaceBinding{}, "", errors.New("path outside authorized directories")
}
