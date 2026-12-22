package inspectionauth

import (
	"context"
	"testing"
)

func TestCredentialPlaintextIsOnlyReturnedOnRotation(t *testing.T) {
	ctx := context.Background()
	token, hash, _ := GenerateToken()
	repo, cache := &memoryRepository{}, &memoryCache{}
	s := NewService(repo, cache)
	issued, err := s.Put(ctx, Credential{ID: "id", Key: "key", UserID: "user", Token: token, TokenHash: hash, Enabled: true})
	if err != nil || issued.Token != token {
		t.Fatal("issuance must return the new token once", err)
	}
	if len(repo.rows) != 1 || repo.rows[0].Token != "" {
		t.Fatal("plaintext persisted")
	}
	rows, err := s.List(ctx, nil)
	if err != nil || rows[0].Token != "" || cache.rows[0].Token != "" {
		t.Fatal("plaintext exposed by list/cache", err)
	}
	if _, err := s.Authenticate(ctx, token); err != nil {
		t.Fatal("hash authentication failed", err)
	}
	updated, err := s.Put(ctx, Credential{Key: "key", UserID: "user", DisplayName: "renamed"}, false)
	if err != nil || updated.Token != "" {
		t.Fatal("metadata update exposed token", err)
	}
}
