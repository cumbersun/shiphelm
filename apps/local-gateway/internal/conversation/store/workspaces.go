/**
 * @file apps/local-gateway/internal/conversation/store/workspaces.go
 * @module local-gateway/conversation/store
 * @description 本机 workspace_ref 到绝对 real path 的私有映射，路径不进入 Platform 协议。
 * @owner Snow-Web3-BE
 */
package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// ResolveRunWorkspace keeps retries and subsequent turns on the locally bound
// directory. Only an absent reference may select WorkingDir or the user's home.
func (s *Store) ResolveRunWorkspace(ctx context.Context, runID, conversationID, ref, workingDir string) (WorkspaceBinding, error) {
	if ref == "" {
		err := s.db.QueryRowContext(ctx, `SELECT workspace_ref FROM local_runs
			WHERE conversation_id=? AND workspace_ref IS NOT NULL AND workspace_ref<>''
			ORDER BY (run_id=?) DESC, created_at DESC, rowid DESC LIMIT 1`, conversationID, runID).Scan(&ref)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return WorkspaceBinding{}, err
		}
	}
	var binding WorkspaceBinding
	var err error
	if ref != "" {
		binding, err = s.ResolveWorkspace(ctx, ref)
	} else {
		if workingDir == "" {
			workingDir, err = os.UserHomeDir()
			if err != nil {
				return binding, err
			}
		}
		binding, err = s.BindWorkspace(ctx, workingDir)
	}
	if err != nil {
		return binding, err
	}
	info, err := os.Stat(binding.RealPath)
	if err != nil {
		return binding, err
	}
	if !info.IsDir() {
		return binding, errors.New("workspace is not a directory")
	}
	return binding, nil
}

func (s *Store) BindWorkspace(ctx context.Context, path string) (binding WorkspaceBinding, err error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return binding, err
	}
	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return binding, err
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return binding, err
	}
	if !info.IsDir() {
		return binding, errors.New("workspace is not a directory")
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		var created, updated string
		err := tx.QueryRowContext(ctx, `SELECT workspace_ref, path, real_path, display_name, created_at, updated_at FROM workspace_bindings WHERE real_path=?`, realPath).
			Scan(&binding.WorkspaceRef, &binding.Path, &binding.RealPath, &binding.DisplayName, &created, &updated)
		if err == nil {
			binding.CreatedAt, binding.UpdatedAt = parseTime(created), parseTime(updated)
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().UTC()
		binding = WorkspaceBinding{WorkspaceRef: "wsref_" + uuid.NewString(), Path: absPath, RealPath: realPath, DisplayName: filepath.Base(realPath), CreatedAt: now, UpdatedAt: now}
		_, err = tx.ExecContext(ctx, `INSERT INTO workspace_bindings (workspace_ref, path, real_path, display_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			binding.WorkspaceRef, binding.Path, binding.RealPath, binding.DisplayName, timeText(now), timeText(now))
		return err
	})
	return binding, err
}

func (s *Store) ResolveWorkspace(ctx context.Context, workspaceRef string) (WorkspaceBinding, error) {
	var binding WorkspaceBinding
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT workspace_ref,path,real_path,display_name,created_at,updated_at FROM workspace_bindings WHERE workspace_ref=?`, workspaceRef).
		Scan(&binding.WorkspaceRef, &binding.Path, &binding.RealPath, &binding.DisplayName, &created, &updated)
	if err != nil {
		return binding, err
	}
	binding.CreatedAt, binding.UpdatedAt = parseTime(created), parseTime(updated)
	return binding, nil
}
