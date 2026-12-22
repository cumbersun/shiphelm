package inspectionauth

import (
	"context"
	"sync"
	"testing"
)

type memoryRepository struct {
	rows  []Credential
	reads int
}

func (m *memoryRepository) Put(_ context.Context, c Credential, updateToken ...bool) (Credential, error) {
	for i := range m.rows {
		if m.rows[i].Key == c.Key {
			if m.rows[i].UserID != c.UserID {
				return Credential{}, ErrConflict
			}
			if len(updateToken) == 0 || updateToken[0] {
				m.rows[i].Token, m.rows[i].TokenHash = c.Token, c.TokenHash
			}
			m.rows[i].DisplayName, m.rows[i].UpdatedAt = c.DisplayName, c.UpdatedAt
			return m.rows[i], nil
		}
	}
	if len(updateToken) > 0 && !updateToken[0] {
		return Credential{}, ErrNotFound
	}
	m.rows = append(m.rows, c)
	return c, nil
}
func (m *memoryRepository) SetEnabled(_ context.Context, id string, enabled bool) (Credential, error) {
	for i := range m.rows {
		if m.rows[i].ID == id {
			m.rows[i].Enabled = enabled
			return m.rows[i], nil
		}
	}
	return Credential{}, ErrNotFound
}
func (m *memoryRepository) List(context.Context) ([]Credential, error) {
	m.reads++
	return append([]Credential{}, m.rows...), nil
}

type memoryCache struct {
	mu   sync.Mutex
	rows []Credential
	hit  bool
}

func (m *memoryCache) Read(context.Context) ([]Credential, bool, error) {
	return append([]Credential{}, m.rows...), m.hit, nil
}
func (m *memoryCache) Invalidate(context.Context) error { m.hit = false; return nil }
func (m *memoryCache) Write(_ context.Context, rows []Credential) error {
	m.rows = append([]Credential{}, rows...)
	m.hit = true
	return nil
}
func (m *memoryCache) WithLock(ctx context.Context, fn func(context.Context) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(ctx)
}

func TestCredentialCreationAuthenticatesFromCacheAndRecoversAfterEviction(t *testing.T) {
	ctx := context.Background()
	repo, cache := &memoryRepository{}, &memoryCache{}
	service := NewService(repo, cache)
	token, hash, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	credential := Credential{ID: "credential-1", UserID: "11111111-1111-4111-8111-111111111111", TokenHash: hash, Enabled: true}
	if _, err := service.Put(ctx, credential); err != nil {
		t.Fatal(err)
	}
	repo.reads = 0
	got, err := service.Authenticate(ctx, token)
	if err != nil || got.UserID != credential.UserID || repo.reads != 0 {
		t.Fatal("created credential must authenticate through Redis cache")
	}
	cache.hit = false
	got, err = service.Authenticate(ctx, token)
	if err != nil || got.ID != credential.ID || repo.reads != 1 || !cache.hit {
		t.Fatal("cache miss must restore the MongoDB credential")
	}
}

func TestCredentialDisableUpdatesFilteredListsAndAuthentication(t *testing.T) {
	ctx := context.Background()
	repo, cache := &memoryRepository{}, &memoryCache{}
	service := NewService(repo, cache)
	token, hash, _ := GenerateToken()
	if _, err := service.Put(ctx, Credential{ID: "one", TokenHash: hash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetEnabled(ctx, "one", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, token); err != ErrUnauthorized {
		t.Fatalf("disabled credential err=%v", err)
	}
	on, off := true, false
	enabled, err := service.List(ctx, &on)
	if err != nil || len(enabled) != 0 {
		t.Fatal("enabled list contains disabled token")
	}
	disabled, err := service.List(ctx, &off)
	if err != nil || len(disabled) != 1 {
		t.Fatal("disabled list missing credential")
	}
	cache.hit = false
	if _, err := service.Authenticate(ctx, token); err != ErrUnauthorized {
		t.Fatal("Mongo refill revived disabled token")
	}
	if _, err := service.SetEnabled(ctx, "one", true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}
}

func TestPutWithoutRotationPreservesCredential(t *testing.T) {
	ctx := context.Background()
	token, hash, _ := GenerateToken()
	for _, plaintext := range []string{token, ""} {
		repo, cache := &memoryRepository{}, &memoryCache{}
		service := NewService(repo, cache)
		original := Credential{ID: "one", Key: "probe", UserID: "user", DisplayName: "old", Token: plaintext, TokenHash: hash, Enabled: true}
		if _, err := service.Put(ctx, original); err != nil {
			t.Fatal(err)
		}
		updated, err := service.Put(ctx, Credential{Key: "probe", UserID: "user", DisplayName: "new"}, false)
		if err != nil || updated.ID != original.ID || updated.Token != "" || updated.TokenHash != hash || !updated.Enabled || updated.DisplayName != "new" {
			t.Fatal("metadata update changed credential identity or token")
		}
		if _, err := service.Authenticate(ctx, token); err != nil {
			t.Fatal("original token stopped working")
		}
		rows, err := service.List(ctx, nil)
		if err != nil || len(rows) != 1 || rows[0].DisplayName != "new" {
			t.Fatal("name not synchronized to cache")
		}
		if _, err := service.Put(ctx, Credential{Key: "missing", UserID: "user"}, false); err != ErrNotFound {
			t.Fatalf("missing key: %v", err)
		}
	}
}
