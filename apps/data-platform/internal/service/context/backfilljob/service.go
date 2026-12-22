package backfilljob

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound            = errors.New("backfill job not found")
	ErrInvalidJob          = errors.New("invalid backfill job")
	ErrIdempotencyConflict = errors.New("backfill job idempotency key conflicts with another request")
)

type Store interface {
	Create(ctx context.Context, job Job) (Job, error)
	Get(ctx context.Context, id string) (Job, error)
	List(ctx context.Context, limit int) ([]Job, error)
}

type Service struct {
	store Store
	now   func() time.Time
	newID func() (string, error)
}

func NewService(store Store) (*Service, error) {
	if store == nil {
		return nil, fmt.Errorf("backfill job store is required")
	}
	return &Service{store: store, now: time.Now, newID: randomID}, nil
}

func (s *Service) Create(ctx context.Context, request CreateRequest, requestedBy, idempotencyKey string) (Job, error) {
	options, err := NormalizeOptions(request.Type, request.Options)
	if err != nil {
		return Job{}, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if !options.DryRun && idempotencyKey == "" {
		return Job{}, fmt.Errorf("%w: Idempotency-Key is required for live backfill jobs", ErrInvalidJob)
	}
	id, err := s.newID()
	if err != nil {
		return Job{}, fmt.Errorf("generate backfill job ID: %w", err)
	}
	now := s.now().UTC()
	job := Job{
		ID: id, Type: request.Type, Status: StatusQueued, Options: options,
		Progress: Progress{Phase: "queued"}, RequestedBy: strings.TrimSpace(requestedBy),
		IdempotencyKey: idempotencyKey, CreatedAt: now, UpdatedAt: now,
	}
	return s.store.Create(ctx, job)
}

func (s *Service) Get(ctx context.Context, id string) (Job, error) {
	if strings.TrimSpace(id) == "" {
		return Job{}, ErrNotFound
	}
	return s.store.Get(ctx, strings.TrimSpace(id))
}

func (s *Service) List(ctx context.Context, limit int) ([]Job, error) {
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	return s.store.List(ctx, limit)
}

func randomID() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return "bf_" + hex.EncodeToString(data), nil
}
