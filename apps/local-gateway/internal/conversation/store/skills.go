/**
 * @file apps/local-gateway/internal/conversation/store/skills.go
 * @module local-gateway/conversation/store
 * @description 平台 Skill 内容按不可变版本和 SHA-256 摘要校验后原子缓存，内容不进入日志。
 * @owner Snow-Web3-BE
 */
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var ErrSkillDigestMismatch = errors.New("skill content digest mismatch")

func (s *Store) CachedSkill(ctx context.Context, skillID, version, digest string) ([]byte, bool, error) {
	var content []byte
	err := s.db.QueryRowContext(ctx, `SELECT content FROM skill_cache WHERE skill_id=? AND version=? AND digest=?`, skillID, version, digest).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return content, true, nil
}

func (s *Store) CacheSkill(ctx context.Context, skillID, version, digest string, content []byte) error {
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(digest)), "sha256:")
	sum := sha256.Sum256(content)
	if want == "" || !strings.EqualFold(want, hex.EncodeToString(sum[:])) {
		return ErrSkillDigestMismatch
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		now := timeText(time.Now())
		_, err := tx.ExecContext(ctx, `INSERT INTO skill_cache (skill_id,version,digest,content,created_at,last_used_at) VALUES (?,?,?,?,?,?) ON CONFLICT(skill_id,version,digest) DO UPDATE SET last_used_at=excluded.last_used_at`, skillID, version, digest, content, now, now)
		return err
	})
}
