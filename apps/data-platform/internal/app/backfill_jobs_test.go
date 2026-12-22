package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"
)

type memoryBackfillJobStore struct {
	jobs []backfilljob.Job
}

func (s *memoryBackfillJobStore) Create(_ context.Context, job backfilljob.Job) (backfilljob.Job, error) {
	if job.IdempotencyKey != "" {
		for _, existing := range s.jobs {
			if existing.IdempotencyKey == job.IdempotencyKey {
				if existing.Type != job.Type || existing.Options != job.Options {
					return backfilljob.Job{}, backfilljob.ErrIdempotencyConflict
				}
				return existing, nil
			}
		}
	}
	s.jobs = append(s.jobs, job)
	return job, nil
}

func (s *memoryBackfillJobStore) Get(_ context.Context, id string) (backfilljob.Job, error) {
	for _, job := range s.jobs {
		if job.ID == id {
			return job, nil
		}
	}
	return backfilljob.Job{}, backfilljob.ErrNotFound
}

func (s *memoryBackfillJobStore) List(_ context.Context, limit int) ([]backfilljob.Job, error) {
	if limit > len(s.jobs) {
		limit = len(s.jobs)
	}
	return append([]backfilljob.Job(nil), s.jobs[:limit]...), nil
}

func TestBackfillJobHandlerCreatesPersistedDryRunJob(t *testing.T) {
	store := &memoryBackfillJobStore{}
	service, _ := backfilljob.NewService(store)
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	if err := registerBackfillJobHandler(mux, cfg, service); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, cfg.Server.BackfillJobs.Path, bytes.NewBufferString(`{
		"type":"s3-history",
		"options":{"source":"all","batch_size":100,"concurrency":2,"rate_per_second":2}
	}`))
	request.Header.Set("Authorization", "Bearer admin-token")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "dev-full-dry-run-1")
	request.Header.Set("X-Requested-By", "bodhi")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var job backfilljob.Job
	if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Status != backfilljob.StatusQueued || !job.Options.DryRun || job.RequestedBy != "bodhi" || len(store.jobs) != 1 {
		t.Fatalf("job = %+v, stored = %d", job, len(store.jobs))
	}
	if response.Header().Get("Location") != cfg.Server.BackfillJobs.Path+"/"+job.ID {
		t.Fatalf("Location = %q", response.Header().Get("Location"))
	}
}

func TestBackfillJobHandlerReturnsSameJobForIdempotencyKey(t *testing.T) {
	store := &memoryBackfillJobStore{}
	service, _ := backfilljob.NewService(store)
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	_ = registerBackfillJobHandler(mux, cfg, service)
	var ids []string
	for range 2 {
		request := httptest.NewRequest(http.MethodPost, cfg.Server.BackfillJobs.Path, bytes.NewBufferString(`{"type":"mongo-context-search","options":{}}`))
		request.Header.Set("Authorization", "Bearer admin-token")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", "mongo-history-1")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		var job backfilljob.Job
		_ = json.Unmarshal(response.Body.Bytes(), &job)
		ids = append(ids, job.ID)
	}
	if len(store.jobs) != 1 || ids[0] == "" || ids[0] != ids[1] {
		t.Fatalf("stored = %d, ids = %#v", len(store.jobs), ids)
	}
}

func TestBackfillJobHandlerReadsJobStatus(t *testing.T) {
	store := &memoryBackfillJobStore{}
	service, _ := backfilljob.NewService(store)
	job, err := service.Create(context.Background(), backfilljob.CreateRequest{Type: backfilljob.TypeS3History}, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	_ = registerBackfillJobHandler(mux, cfg, service)
	request := httptest.NewRequest(http.MethodGet, cfg.Server.BackfillJobs.Path+"/"+job.ID, nil)
	request.Header.Set("Authorization", "Bearer admin-token")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(job.ID)) {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestBackfillJobHandlerRequiresIdempotencyKeyForLiveJob(t *testing.T) {
	store := &memoryBackfillJobStore{}
	service, _ := backfilljob.NewService(store)
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	_ = registerBackfillJobHandler(mux, cfg, service)
	request := httptest.NewRequest(http.MethodPost, cfg.Server.BackfillJobs.Path, bytes.NewBufferString(`{"type":"s3-history","options":{"dry_run":false}}`))
	request.Header.Set("Authorization", "Bearer admin-token")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || len(store.jobs) != 0 {
		t.Fatalf("status = %d, body = %s, stored = %d", response.Code, response.Body.String(), len(store.jobs))
	}
}

func TestBackfillJobHandlerRejectsIdempotencyKeyWithDifferentOptions(t *testing.T) {
	store := &memoryBackfillJobStore{}
	service, _ := backfilljob.NewService(store)
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	_ = registerBackfillJobHandler(mux, cfg, service)
	for index, source := range []string{"task_artifact", "requirement_asset"} {
		request := httptest.NewRequest(http.MethodPost, cfg.Server.BackfillJobs.Path,
			bytes.NewBufferString(`{"type":"s3-history","options":{"source":"`+source+`","dry_run":true}}`))
		request.Header.Set("Authorization", "Bearer admin-token")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", "same-key")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if index == 0 && response.Code != http.StatusAccepted {
			t.Fatalf("first status = %d, body = %s", response.Code, response.Body.String())
		}
		if index == 1 && response.Code != http.StatusConflict {
			t.Fatalf("second status = %d, body = %s", response.Code, response.Body.String())
		}
	}
}

func TestBackfillJobHandlerRequiresAdminToken(t *testing.T) {
	service, _ := backfilljob.NewService(&memoryBackfillJobStore{})
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	_ = registerBackfillJobHandler(mux, cfg, service)
	request := httptest.NewRequest(http.MethodGet, cfg.Server.BackfillJobs.Path, nil)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestBackfillJobHandlerRejectsOutOfRangeListLimit(t *testing.T) {
	service, _ := backfilljob.NewService(&memoryBackfillJobStore{})
	cfg := backfillJobTestConfig()
	mux := http.NewServeMux()
	_ = registerBackfillJobHandler(mux, cfg, service)
	request := httptest.NewRequest(http.MethodGet, cfg.Server.BackfillJobs.Path+"?limit=0", nil)
	request.Header.Set("Authorization", "Bearer admin-token")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func backfillJobTestConfig() config.Config {
	cfg := config.DefaultConfig()
	cfg.Server.BackfillJobs.Enabled = true
	cfg.Server.BackfillJobs.Token = "admin-token"
	return cfg
}
