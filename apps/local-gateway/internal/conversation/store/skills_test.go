package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"
)

func TestCacheSkillValidatesDigestBeforePersisting(t *testing.T) {
	ctx := context.Background()
	durable, err := Open(ctx, filepath.Join(t.TempDir(), "conversation-v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	content := []byte("# Skill\nDo the work")
	sum := sha256.Sum256(content)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if err := durable.CacheSkill(ctx, "skill-1", "1.0.0", digest, content); err != nil {
		t.Fatal(err)
	}
	got, found, err := durable.CachedSkill(ctx, "skill-1", "1.0.0", digest)
	if err != nil || !found || string(got) != string(content) {
		t.Fatalf("found=%v content=%q err=%v", found, got, err)
	}
	if err := durable.CacheSkill(ctx, "skill-2", "1.0.0", digest, []byte("tampered")); !errors.Is(err, ErrSkillDigestMismatch) {
		t.Fatalf("expected digest mismatch, got %v", err)
	}
	if _, found, err := durable.CachedSkill(ctx, "skill-2", "1.0.0", digest); err != nil || found {
		t.Fatalf("mismatched content persisted: found=%v err=%v", found, err)
	}
}
