package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"
)

const maximumBackfillJobBodyBytes = 64 * 1024

type backfillJobHandler struct {
	config   config.BackfillJobsConfig
	basePath string
	service  *backfilljob.Service
}

func registerBackfillJobHandler(mux *http.ServeMux, cfg config.Config, service *backfilljob.Service) error {
	if !cfg.Server.BackfillJobs.Enabled {
		return nil
	}
	if mux == nil {
		return fmt.Errorf("backfill job HTTP mux is required")
	}
	if service == nil {
		return fmt.Errorf("backfill job service is required")
	}
	basePath := strings.TrimSuffix(strings.TrimSpace(cfg.Server.BackfillJobs.Path), "/")
	handler := &backfillJobHandler{config: cfg.Server.BackfillJobs, basePath: basePath, service: service}
	mux.Handle(basePath, handler)
	mux.Handle(basePath+"/", handler)
	return nil
}

func (h *backfillJobHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if !authorizedBearer(request.Header.Get("Authorization"), h.config.Token) {
		response.Header().Set("WWW-Authenticate", `Bearer realm="data-platform-admin"`)
		writeJSONError(response, http.StatusUnauthorized, "unauthorized", "a valid backfill admin token is required")
		return
	}
	path := strings.TrimSuffix(request.URL.Path, "/")
	if path == h.basePath {
		handleCollection := map[string]func(http.ResponseWriter, *http.Request){
			http.MethodPost: h.create,
			http.MethodGet:  h.list,
		}[request.Method]
		if handleCollection == nil {
			response.Header().Set("Allow", "GET, POST")
			writeJSONError(response, http.StatusMethodNotAllowed, "method_not_allowed", "only GET and POST are supported")
			return
		}
		handleCollection(response, request)
		return
	}
	if !strings.HasPrefix(path, h.basePath+"/") || strings.Contains(strings.TrimPrefix(path, h.basePath+"/"), "/") {
		writeJSONError(response, http.StatusNotFound, "not_found", "backfill job was not found")
		return
	}
	if request.Method != http.MethodGet {
		response.Header().Set("Allow", http.MethodGet)
		writeJSONError(response, http.StatusMethodNotAllowed, "method_not_allowed", "only GET is supported")
		return
	}
	h.get(response, request, strings.TrimPrefix(path, h.basePath+"/"))
}

func (h *backfillJobHandler) create(response http.ResponseWriter, request *http.Request) {
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSONError(response, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
		return
	}
	request.Body = http.MaxBytesReader(response, request.Body, maximumBackfillJobBodyBytes)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	var input backfilljob.CreateRequest
	if err := decoder.Decode(&input); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeJSONError(response, http.StatusRequestEntityTooLarge, "payload_too_large", "backfill job request exceeds 64 KiB")
			return
		}
		writeJSONError(response, http.StatusBadRequest, "invalid_request", "request body must be valid backfill job JSON")
		return
	}
	if err := ensureJSONEOF(decoder); err != nil {
		writeJSONError(response, http.StatusBadRequest, "invalid_request", "request body must contain one JSON object")
		return
	}
	idempotencyKey := strings.TrimSpace(request.Header.Get("Idempotency-Key"))
	if len(idempotencyKey) > 128 {
		writeJSONError(response, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key cannot exceed 128 characters")
		return
	}
	requestedBy := strings.TrimSpace(request.Header.Get("X-Requested-By"))
	if requestedBy == "" {
		requestedBy = "internal-api"
	}
	if len(requestedBy) > 128 {
		writeJSONError(response, http.StatusBadRequest, "invalid_requested_by", "X-Requested-By cannot exceed 128 characters")
		return
	}
	job, err := h.service.Create(request.Context(), input, requestedBy, idempotencyKey)
	if err != nil {
		if errors.Is(err, backfilljob.ErrIdempotencyConflict) {
			writeJSONError(response, http.StatusConflict, "idempotency_conflict", "Idempotency-Key was already used for different backfill job options")
			return
		}
		if errors.Is(err, backfilljob.ErrInvalidJob) {
			writeJSONError(response, http.StatusBadRequest, "invalid_job", err.Error())
			return
		}
		writeJSONError(response, http.StatusServiceUnavailable, "job_store_unavailable", "backfill job could not be created")
		return
	}
	response.Header().Set("Location", h.basePath+"/"+job.ID)
	writeJSON(response, http.StatusAccepted, job)
}

func (h *backfillJobHandler) get(response http.ResponseWriter, request *http.Request, id string) {
	job, err := h.service.Get(request.Context(), id)
	if errors.Is(err, backfilljob.ErrNotFound) {
		writeJSONError(response, http.StatusNotFound, "not_found", "backfill job was not found")
		return
	}
	if err != nil {
		writeJSONError(response, http.StatusServiceUnavailable, "job_store_unavailable", "backfill job could not be read")
		return
	}
	writeJSON(response, http.StatusOK, job)
}

func (h *backfillJobHandler) list(response http.ResponseWriter, request *http.Request) {
	limit := 20
	if raw := strings.TrimSpace(request.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeJSONError(response, http.StatusBadRequest, "invalid_limit", "limit must be an integer between 1 and 100")
			return
		}
		if parsed < 1 || parsed > 100 {
			writeJSONError(response, http.StatusBadRequest, "invalid_limit", "limit must be an integer between 1 and 100")
			return
		}
		limit = parsed
	}
	jobs, err := h.service.List(request.Context(), limit)
	if err != nil {
		if strings.Contains(err.Error(), "limit") {
			writeJSONError(response, http.StatusBadRequest, "invalid_limit", err.Error())
			return
		}
		writeJSONError(response, http.StatusServiceUnavailable, "job_store_unavailable", "backfill jobs could not be read")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": jobs})
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return fmt.Errorf("extra JSON value")
	}
	return err
}
