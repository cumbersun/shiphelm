package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
)

type recordingFileFailureStore struct {
	query contextrepo.FileFailureQuery
	page  contextrepo.FileFailurePage
	err   error
}

func (s *recordingFileFailureStore) ListFailures(_ context.Context, query contextrepo.FileFailureQuery) (contextrepo.FileFailurePage, error) {
	s.query = query
	return s.page, s.err
}

func TestFileFailureHandlerListsFilteredDiagnostics(t *testing.T) {
	updatedAt := time.Date(2026, 8, 31, 10, 30, 0, 0, time.UTC)
	store := &recordingFileFailureStore{page: contextrepo.FileFailurePage{
		Items: []contextrepo.FileFailure{{
			NamespaceID: "default", SourceType: "task_artifact", SourceID: "artifact-1",
			RequirementID: "requirement-1", Title: "failure.md", Status: contextrepo.FileStatusFailed,
			ErrorCode: "FILE_PARSE_FAILED", ErrorMessage: "invalid markdown",
			ParserVersion: 6, NormalizerVersion: 2, TokenizerVersion: 2,
			ChunkCount: 3, ActiveChunkCount: 0, ChunkCountMatches: false, UpdatedAt: updatedAt,
		}},
		Limit: 200, Offset: 5, Total: 118, HasMore: false,
	}}
	cfg := fileFailureTestConfig()
	mux := http.NewServeMux()
	if err := registerFileFailureHandler(mux, cfg, store); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet,
		contextFileFailuresPath+"?status=FAILED&source_type=task_artifact&source_id=artifact-1&limit=200&offset=5", nil)
	request.Header.Set("Authorization", "Bearer admin-token")
	response := httptest.NewRecorder()

	mux.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(store.query.Statuses) != 1 || store.query.Statuses[0] != contextrepo.FileStatusFailed ||
		store.query.SourceType != "task_artifact" || store.query.SourceID != "artifact-1" ||
		store.query.NamespaceID != "default" || store.query.Limit != 200 || store.query.Offset != 5 {
		t.Fatalf("query=%+v", store.query)
	}
	var body contextrepo.FileFailurePage
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 118 || len(body.Items) != 1 || body.Items[0].ErrorCode != "FILE_PARSE_FAILED" ||
		body.Items[0].ActiveChunkCount != 0 || body.Items[0].ChunkCountMatches {
		t.Fatalf("body=%+v", body)
	}
}

func TestFileFailureHandlerDefaultsToFailedAndUnsupported(t *testing.T) {
	store := &recordingFileFailureStore{page: contextrepo.FileFailurePage{Items: []contextrepo.FileFailure{}}}
	cfg := fileFailureTestConfig()
	mux := http.NewServeMux()
	_ = registerFileFailureHandler(mux, cfg, store)
	request := httptest.NewRequest(http.MethodGet, contextFileFailuresPath, nil)
	request.Header.Set("Authorization", "Bearer admin-token")
	response := httptest.NewRecorder()

	mux.ServeHTTP(response, request)

	if response.Code != http.StatusOK || len(store.query.Statuses) != 2 ||
		store.query.Statuses[0] != contextrepo.FileStatusFailed ||
		store.query.Statuses[1] != contextrepo.FileStatusUnsupported ||
		store.query.Limit != 100 || store.query.Offset != 0 {
		t.Fatalf("status=%d query=%+v body=%s", response.Code, store.query, response.Body.String())
	}
}

func TestFileFailureHandlerRejectsInvalidQueryBeforeStore(t *testing.T) {
	store := &recordingFileFailureStore{}
	cfg := fileFailureTestConfig()
	mux := http.NewServeMux()
	_ = registerFileFailureHandler(mux, cfg, store)
	request := httptest.NewRequest(http.MethodGet, contextFileFailuresPath+"?status=READY&limit=501", nil)
	request.Header.Set("Authorization", "Bearer admin-token")
	response := httptest.NewRecorder()

	mux.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || store.query.NamespaceID != "" {
		t.Fatalf("status=%d query=%+v body=%s", response.Code, store.query, response.Body.String())
	}
}

func TestFileFailureHandlerRequiresAdminToken(t *testing.T) {
	store := &recordingFileFailureStore{}
	cfg := fileFailureTestConfig()
	mux := http.NewServeMux()
	_ = registerFileFailureHandler(mux, cfg, store)
	response := httptest.NewRecorder()

	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, contextFileFailuresPath, nil))

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func fileFailureTestConfig() config.Config {
	cfg := config.DefaultConfig()
	cfg.Server.BackfillJobs.Enabled = true
	cfg.Server.BackfillJobs.Token = "admin-token"
	cfg.Modules.Context.NamespaceID = "default"
	return cfg
}
