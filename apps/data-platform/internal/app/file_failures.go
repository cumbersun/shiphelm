package app

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/data-platform/internal/config"
	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

const contextFileFailuresPath = "/internal/admin/data/context/file-failures"

type fileFailureStore interface {
	ListFailures(context.Context, contextrepo.FileFailureQuery) (contextrepo.FileFailurePage, error)
}

type fileFailureHandler struct {
	config      config.BackfillJobsConfig
	namespaceID string
	store       fileFailureStore
}

func registerFileFailureHandler(mux *http.ServeMux, cfg config.Config, store fileFailureStore) error {
	if !cfg.Server.BackfillJobs.Enabled {
		return nil
	}
	if mux == nil {
		return fmt.Errorf("file failure HTTP mux is required")
	}
	if store == nil {
		return fmt.Errorf("file failure store is required")
	}
	namespaceID := strings.TrimSpace(cfg.Modules.Context.NamespaceID)
	if namespaceID == "" {
		return fmt.Errorf("Context namespace ID is required")
	}
	mux.Handle(contextFileFailuresPath, &fileFailureHandler{
		config: cfg.Server.BackfillJobs, namespaceID: namespaceID, store: store,
	})
	return nil
}

func (h *fileFailureHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if !authorizedBearer(request.Header.Get("Authorization"), h.config.Token) {
		response.Header().Set("WWW-Authenticate", `Bearer realm="data-platform-admin"`)
		writeJSONError(response, http.StatusUnauthorized, "unauthorized", "a valid backfill admin token is required")
		return
	}
	if request.Method != http.MethodGet {
		response.Header().Set("Allow", http.MethodGet)
		writeJSONError(response, http.StatusMethodNotAllowed, "method_not_allowed", "only GET is supported")
		return
	}
	query, err := parseFileFailureQuery(request, h.namespaceID)
	if err != nil {
		writeJSONError(response, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	page, err := h.store.ListFailures(request.Context(), query)
	if err != nil {
		writeJSONError(response, http.StatusServiceUnavailable, "file_diagnostics_unavailable", "file diagnostics could not be read")
		return
	}
	if page.Items == nil {
		page.Items = []contextrepo.FileFailure{}
	}
	writeJSON(response, http.StatusOK, page)
}

func parseFileFailureQuery(request *http.Request, namespaceID string) (contextrepo.FileFailureQuery, error) {
	limit, err := parseBoundedQueryInt(request, "limit", 100, 0, 500)
	if err != nil {
		return contextrepo.FileFailureQuery{}, err
	}
	offset, err := parseBoundedQueryInt(request, "offset", 0, -1, 100_000)
	if err != nil {
		return contextrepo.FileFailureQuery{}, err
	}
	statuses, err := parseFileFailureStatuses(request.URL.Query()["status"])
	if err != nil {
		return contextrepo.FileFailureQuery{}, err
	}
	sourceType := contextv1.ObjectType(strings.TrimSpace(request.URL.Query().Get("source_type")))
	if sourceType != "" && !sourceType.Valid() {
		return contextrepo.FileFailureQuery{}, fmt.Errorf("source_type must be task_artifact or requirement_asset")
	}
	sourceID := strings.TrimSpace(request.URL.Query().Get("source_id"))
	if len(sourceID) > 256 {
		return contextrepo.FileFailureQuery{}, fmt.Errorf("source_id cannot exceed 256 characters")
	}
	return contextrepo.FileFailureQuery{
		NamespaceID: strings.TrimSpace(namespaceID), Statuses: statuses,
		SourceType: sourceType, SourceID: sourceID, Limit: limit, Offset: int64(offset),
	}, nil
}

func parseBoundedQueryInt(request *http.Request, name string, fallback, minimumExclusive, maximum int) (int, error) {
	raw := strings.TrimSpace(request.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= minimumExclusive || value > maximum {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", name, minimumExclusive+1, maximum)
	}
	return value, nil
}

func parseFileFailureStatuses(values []string) ([]contextrepo.FileStatus, error) {
	if len(values) == 0 {
		return []contextrepo.FileStatus{contextrepo.FileStatusFailed, contextrepo.FileStatusUnsupported}, nil
	}
	statuses := make([]contextrepo.FileStatus, 0, len(values))
	seen := make(map[contextrepo.FileStatus]struct{})
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			status := contextrepo.FileStatus(strings.ToUpper(strings.TrimSpace(part)))
			switch status {
			case contextrepo.FileStatusProcessing, contextrepo.FileStatusReady, contextrepo.FileStatusFailed,
				contextrepo.FileStatusDeleted, contextrepo.FileStatusUnsupported:
			default:
				return nil, fmt.Errorf("status must be PROCESSING, READY, FAILED, DELETED, or UNSUPPORTED")
			}
			if _, exists := seen[status]; exists {
				continue
			}
			seen[status] = struct{}{}
			statuses = append(statuses, status)
		}
	}
	if len(statuses) == 0 {
		return nil, fmt.Errorf("status cannot be empty")
	}
	return statuses, nil
}
