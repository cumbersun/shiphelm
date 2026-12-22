package productacceptance

import (
	"context"
	"path"
	"strings"

	"github.com/google/uuid"
)

func validCleanupBasePath(base string) bool {
	return base == "" || (strings.TrimSpace(base) == base && path.Clean(base) == base && !strings.HasPrefix(base, "/") && !strings.HasPrefix(base, "../") && base != ".." && !strings.Contains(base, "\\"))
}

func exclusiveAcceptanceObjectKey(key, base string) bool {
	if key == "" || path.Clean(key) != key || strings.Contains(key, "\\") || !validCleanupBasePath(base) {
		return false
	}
	relative := key
	if base != "" {
		if !strings.HasPrefix(key, base+"/") {
			return false
		}
		relative = strings.TrimPrefix(key, base+"/")
	}
	// S3 withBasePath is idempotent when the logical artifact key already
	// begins with BasePath, including BasePath=artifacts/unknown.
	if !strings.HasPrefix(relative, "artifacts/") && !((base == "artifacts" || strings.HasPrefix(base, "artifacts/")) && strings.HasPrefix(key, "artifacts/")) {
		return false
	}
	id, err := uuid.Parse(path.Base(path.Dir(key)))
	return err == nil && id != uuid.Nil && id.String() == path.Base(path.Dir(key)) && path.Base(key) != "."
}

// CleanupUnpublishedObject makes one best-effort attempt for an exclusive object
// known to have been rejected before publication. It never schedules retries.
// Metadata of any status retains bytes; unknown publication outcomes must not call this.
func (s *Store) CleanupUnpublishedObject(ctx context.Context, bucket, key, base string, remove func(context.Context, string) error) error {
	if s != nil && s.inTx {
		return ErrInvalidState
	}
	if s == nil || s.db == nil || strings.TrimSpace(bucket) == "" || bucket != strings.TrimSpace(bucket) || !exclusiveAcceptanceObjectKey(key, base) || remove == nil {
		return ErrInvalidInput
	}
	var references int64
	if err := s.db.WithContext(ctx).Table("storage_objects").Where("bucket=? AND object_key=?", bucket, key).Count(&references).Error; err != nil {
		return err
	}
	if references != 0 {
		return nil
	}
	return remove(ctx, key)
}
