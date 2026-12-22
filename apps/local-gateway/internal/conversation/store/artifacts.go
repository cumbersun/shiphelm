package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ArtifactDirectory is local-only configuration, never a provider cwd.
func (s *Store) ArtifactDirectory(ctx context.Context, conversationID string) (string, error) {
	var ref string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, "artifact_directory:"+conversationID).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return ref, err
}

func (s *Store) SetArtifactDirectory(ctx context.Context, conversationID, ref string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO meta(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, "artifact_directory:"+conversationID, ref, timeText(time.Now().UTC()))
		return err
	})
}
