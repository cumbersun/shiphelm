// Package inspectionstore supplies database/cache boundary fakes for inspection API tests.
package inspectionstore

import (
	"context"
	"sync"

	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
)

type Repository struct {
	mu   sync.Mutex
	Rows []inspectionauth.Credential
	Err  error
}

func (r *Repository) Put(_ context.Context, c inspectionauth.Credential, updateToken ...bool) (inspectionauth.Credential, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return inspectionauth.Credential{}, r.Err
	}
	for i := range r.Rows {
		if r.Rows[i].Key == c.Key {
			if r.Rows[i].UserID != c.UserID {
				return inspectionauth.Credential{}, inspectionauth.ErrConflict
			}
			if len(updateToken) == 0 || updateToken[0] {
				r.Rows[i].Token, r.Rows[i].TokenHash = c.Token, c.TokenHash
			}
			r.Rows[i].DisplayName, r.Rows[i].UpdatedAt = c.DisplayName, c.UpdatedAt
			return r.Rows[i], nil
		}
	}
	if len(updateToken) > 0 && !updateToken[0] {
		return inspectionauth.Credential{}, inspectionauth.ErrNotFound
	}
	r.Rows = append(r.Rows, c)
	return c, nil
}
func (r *Repository) List(context.Context) ([]inspectionauth.Credential, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]inspectionauth.Credential{}, r.Rows...), r.Err
}
func (r *Repository) SetEnabled(_ context.Context, id string, enabled bool) (inspectionauth.Credential, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return inspectionauth.Credential{}, r.Err
	}
	for i := range r.Rows {
		if r.Rows[i].ID == id {
			r.Rows[i].Enabled = enabled
			return r.Rows[i], nil
		}
	}
	return inspectionauth.Credential{}, inspectionauth.ErrNotFound
}

type Cache struct {
	mu, workflow      sync.Mutex
	rows              []inspectionauth.Credential
	hit               bool
	ReadErr, WriteErr error
}

func (c *Cache) Read(context.Context) ([]inspectionauth.Credential, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]inspectionauth.Credential{}, c.rows...), c.hit, c.ReadErr
}
func (c *Cache) Invalidate(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hit = false
	return c.ReadErr
}
func (c *Cache) Write(_ context.Context, rows []inspectionauth.Credential) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.WriteErr != nil {
		return c.WriteErr
	}
	c.rows = append([]inspectionauth.Credential{}, rows...)
	c.hit = true
	return nil
}
func (c *Cache) WithLock(ctx context.Context, fn func(context.Context) error) error {
	c.workflow.Lock()
	defer c.workflow.Unlock()
	return fn(ctx)
}
func New(rows ...inspectionauth.Credential) (*inspectionauth.Service, *Repository, *Cache) {
	repo, cache := &Repository{Rows: rows}, &Cache{}
	return inspectionauth.NewService(repo, cache), repo, cache
}
