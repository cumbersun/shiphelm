package inspectionauth

import (
	"context"
	"crypto/subtle"
	"errors"
)

var (
	ErrConflict     = errors.New("inspection key or token conflicts with an existing credential")
	ErrNotFound     = errors.New("inspection credential not found")
	ErrUnauthorized = errors.New("unauthorized")
	ErrUnavailable  = errors.New("inspection credential storage unavailable")
)

// Repository persists token hashes and metadata; plaintext is returned only on issuance.
type Repository interface {
	Put(context.Context, Credential, ...bool) (Credential, error)
	SetEnabled(context.Context, string, bool) (Credential, error)
	List(context.Context) ([]Credential, error)
}

// Cache stores a small credential snapshot shared by all Backend instances.
// Writes and cache fills share a distributed lock so old reads cannot undo a disable.
type Cache interface {
	Read(context.Context) ([]Credential, bool, error)
	WithLock(context.Context, func(context.Context) error) error
	Invalidate(context.Context) error
	Write(context.Context, []Credential) error
}

type Service struct {
	repo  Repository
	cache Cache
}

func NewService(repo Repository, cache Cache) *Service { return &Service{repo: repo, cache: cache} }

// Put rotates by default; false updates only the name of an existing credential. The repository preserves identity,
// creation time, user binding and enabled state when the key already exists.
func (s *Service) Put(ctx context.Context, credential Credential, updateToken ...bool) (Credential, error) {
	if s == nil || s.repo == nil || s.cache == nil {
		return Credential{}, ErrUnavailable
	}
	plaintext := credential.Token
	credential.Token = ""
	var stored Credential
	err := s.cache.WithLock(ctx, func(ctx context.Context) error {
		if err := s.cache.Invalidate(ctx); err != nil {
			return err
		}
		var err error
		stored, err = s.repo.Put(ctx, credential, updateToken...)
		if err != nil {
			return err
		}
		return s.refill(ctx)
	})
	stored.Token = ""
	if err == nil && (len(updateToken) == 0 || updateToken[0]) {
		stored.Token = plaintext
	}
	return stored, err
}

func (s *Service) refill(ctx context.Context) error {
	rows, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	return s.cache.Write(ctx, withoutPlaintext(rows))
}

func (s *Service) List(ctx context.Context, enabled *bool) ([]Credential, error) {
	if s == nil || s.repo == nil || s.cache == nil {
		return nil, ErrUnavailable
	}
	rows, hit, err := s.cache.Read(ctx)
	if err != nil {
		return nil, err
	}
	if !hit {
		err = s.cache.WithLock(ctx, func(ctx context.Context) error {
			var err error
			rows, hit, err = s.cache.Read(ctx)
			if err != nil || hit {
				return err
			}
			rows, err = s.repo.List(ctx)
			if err != nil {
				return err
			}
			return s.cache.Write(ctx, withoutPlaintext(rows))
		})
		if err != nil {
			return nil, err
		}
	}
	result := make([]Credential, 0, len(rows))
	for _, row := range rows {
		if enabled == nil || row.Enabled == *enabled {
			row.Token = ""
			result = append(result, row)
		}
	}
	return result, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (Credential, error) {
	if !ValidToken(token) {
		return Credential{}, ErrUnauthorized
	}
	rows, err := s.List(ctx, nil)
	if err != nil {
		return Credential{}, err
	}
	hash := HashToken(token)
	for _, row := range rows {
		if row.Enabled && subtle.ConstantTimeCompare([]byte(hash), []byte(row.TokenHash)) == 1 {
			return row, nil
		}
	}
	return Credential{}, ErrUnauthorized
}

func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) (Credential, error) {
	if s == nil || s.repo == nil || s.cache == nil {
		return Credential{}, ErrUnavailable
	}
	var result Credential
	err := s.cache.WithLock(ctx, func(ctx context.Context) error {
		if err := s.cache.Invalidate(ctx); err != nil {
			return err
		}
		var err error
		result, err = s.repo.SetEnabled(ctx, id, enabled)
		if err != nil {
			return err
		}
		return s.refill(ctx)
	})
	result.Token = ""
	return result, err
}

func withoutPlaintext(rows []Credential) []Credential {
	clean := append([]Credential(nil), rows...)
	for i := range clean {
		clean[i].Token = ""
	}
	return clean
}
