package handler

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/pkg/contextbackfill"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

const (
	contextBackfillRequestMaxBytes int64 = 64 << 10
	defaultContextBackfillBaseURL        = "http://infra-pre-services.excore.tokyo/gate-aicp-data"
	// Temporary PRE-only fallback for the first-release backfill verification.
	// Remove it after the Backend deployment receives the shared secret normally.
	defaultContextBackfillToken = "b678241302123a284cac9f56aa7a80c7b6351a642bd5d16ebb578c0b63cf12dd"
	contextBackfillTokenEnv     = "DATA_PLATFORM_BACKFILL_JOBS_TOKEN"

	contextManualConsumeRequestMaxBytes int64 = 1 << 20
	contextManualConsumeTimeout               = 3*time.Minute + 5*time.Second
	contextManualConsumeTokenEnv              = "DATA_PLATFORM_MANUAL_CONSUME_TOKEN"
	// Temporary PRE-only fallback for the first-release MQ consumer verification.
	// Remove it after the Backend deployment receives the shared secret normally.
	defaultContextManualConsumeToken = "fc8edb6b80f0d4fb03d8e9fd814b61a6d7d0f0407e8d0d3737b8e3d6e8f33ffd"
)

type contextBackfillJobPath struct {
	ID string `path:"id"`
}

func CreateContextBackfillJobHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	client, clientErr := newContextBackfillClient(svcCtx)
	return func(w http.ResponseWriter, r *http.Request) {
		if clientErr != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_BACKFILL_UNAVAILABLE", "Context backfill proxy is not configured")
			return
		}
		var input contextbackfill.CreateRequest
		r.Body = http.MaxBytesReader(w, r.Body, contextBackfillRequestMaxBytes)
		if err := decodeAgentMCPJSON(r, &input); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		if err := input.Validate(); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		requestedBy, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		job, err := client.CreateJob(r.Context(), input, r.Header.Get("Idempotency-Key"), requestedBy)
		if err != nil {
			writeContextBackfillError(w, r, err)
			return
		}
		w.Header().Set("Location", "/api/admin/context/backfill-jobs/"+job.ID)
		lifecyclehttp.WriteSuccess(w, r, http.StatusAccepted, job)
	}
}

func GetContextBackfillJobHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	client, clientErr := newContextBackfillClient(svcCtx)
	return func(w http.ResponseWriter, r *http.Request) {
		if clientErr != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_BACKFILL_UNAVAILABLE", "Context backfill proxy is not configured")
			return
		}
		var path contextBackfillJobPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			path.ID = strings.TrimSpace(r.PathValue("id"))
		}
		if path.ID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "backfill job ID is required")
			return
		}
		job, err := client.GetJob(r.Context(), path.ID)
		if err != nil {
			writeContextBackfillError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, job)
	}
}

func ListContextBackfillJobsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	client, clientErr := newContextBackfillClient(svcCtx)
	return func(w http.ResponseWriter, r *http.Request) {
		if clientErr != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_BACKFILL_UNAVAILABLE", "Context backfill proxy is not configured")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 100 {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "limit must be an integer between 1 and 100")
				return
			}
			limit = parsed
		}
		jobs, err := client.ListJobs(r.Context(), limit)
		if err != nil {
			writeContextBackfillError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, jobs)
	}
}

func ListContextFileFailuresHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	client, clientErr := newContextBackfillClient(svcCtx)
	return func(w http.ResponseWriter, r *http.Request) {
		if clientErr != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_BACKFILL_UNAVAILABLE", "Context backfill proxy is not configured")
			return
		}
		query, err := parseContextFileFailureQuery(r)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		page, err := client.ListFileFailures(r.Context(), query)
		if err != nil {
			writeContextBackfillError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, page)
	}
}

func parseContextFileFailureQuery(r *http.Request) (contextbackfill.FileFailureQuery, error) {
	limit, err := parseContextFileFailureInteger(r, "limit", 100, 0, 500)
	if err != nil {
		return contextbackfill.FileFailureQuery{}, err
	}
	offset, err := parseContextFileFailureInteger(r, "offset", 0, -1, 100_000)
	if err != nil {
		return contextbackfill.FileFailureQuery{}, err
	}
	statusValues := r.URL.Query()["status"]
	statuses := make([]string, 0, len(statusValues))
	if len(statusValues) == 0 {
		statuses = append(statuses, "FAILED", "UNSUPPORTED")
	} else {
		seen := make(map[string]struct{})
		for _, value := range statusValues {
			for _, part := range strings.Split(value, ",") {
				status := strings.ToUpper(strings.TrimSpace(part))
				if status == "" {
					return contextbackfill.FileFailureQuery{}, errors.New("status cannot be empty")
				}
				if _, exists := seen[status]; exists {
					continue
				}
				seen[status] = struct{}{}
				statuses = append(statuses, status)
			}
		}
	}
	query := contextbackfill.FileFailureQuery{
		Statuses: statuses, SourceType: strings.TrimSpace(r.URL.Query().Get("source_type")),
		SourceID: strings.TrimSpace(r.URL.Query().Get("source_id")), Limit: limit, Offset: int64(offset),
	}
	if err := query.Validate(); err != nil {
		return contextbackfill.FileFailureQuery{}, err
	}
	return query, nil
}

func parseContextFileFailureInteger(r *http.Request, name string, fallback, minimumExclusive, maximum int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= minimumExclusive || value > maximum {
		return 0, errors.New(name + " must be an integer between " + strconv.Itoa(minimumExclusive+1) + " and " + strconv.Itoa(maximum))
	}
	return value, nil
}

func ContextManualConsumeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	client, clientErr := newContextManualConsumeClient(svcCtx)
	return func(w http.ResponseWriter, r *http.Request) {
		if clientErr != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_CONSUMER_UNAVAILABLE", "Context consumer proxy is not configured")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, contextManualConsumeRequestMaxBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var maxBytesError *http.MaxBytesError
			if errors.As(err, &maxBytesError) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "event exceeds the 1 MiB request limit")
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "event body could not be read")
			return
		}
		result, err := client.ConsumeContext(r.Context(), bytes.NewReader(body), r.Header.Get("X-Kafka-Key"))
		if err != nil {
			writeContextManualConsumeError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func newContextBackfillClient(svcCtx *svc.ServiceContext) (*contextbackfill.Client, error) {
	if svcCtx == nil {
		return nil, errors.New("service context is required")
	}
	conf := svcCtx.Conf().ContextBackfill
	baseURL, token := resolveContextBackfillConnection(conf)
	return contextbackfill.NewClient(baseURL, token, time.Duration(conf.TimeoutSeconds)*time.Second)
}

func newContextManualConsumeClient(svcCtx *svc.ServiceContext) (*contextbackfill.Client, error) {
	if svcCtx == nil {
		return nil, errors.New("service context is required")
	}
	baseURL := strings.TrimSpace(svcCtx.Conf().ContextBackfill.BaseURL)
	if baseURL == "" {
		baseURL = defaultContextBackfillBaseURL
	}
	token := strings.TrimSpace(os.Getenv(contextManualConsumeTokenEnv))
	if token == "" {
		token = defaultContextManualConsumeToken
	}
	return contextbackfill.NewClient(baseURL, token, contextManualConsumeTimeout)
}

func resolveContextBackfillConnection(conf config.ContextBackfillConf) (string, string) {
	baseURL := strings.TrimSpace(conf.BaseURL)
	if baseURL == "" {
		baseURL = defaultContextBackfillBaseURL
	}
	token := strings.TrimSpace(conf.Token)
	if token == "" || token == "${"+contextBackfillTokenEnv+"}" {
		token = strings.TrimSpace(os.Getenv(contextBackfillTokenEnv))
	}
	if token == "" {
		token = defaultContextBackfillToken
	}
	return baseURL, token
}

func writeContextBackfillError(w http.ResponseWriter, r *http.Request, err error) {
	var remote *contextbackfill.Error
	if !errors.As(err, &remote) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_BACKFILL_UNAVAILABLE", "Data Platform backfill service is unavailable")
		return
	}
	status := remote.Status
	code := strings.ToUpper(remote.Code)
	message := remote.Message
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= http.StatusInternalServerError {
		status = http.StatusServiceUnavailable
		code = "CONTEXT_BACKFILL_UNAVAILABLE"
		message = "Data Platform backfill service is unavailable"
	}
	if code == "" {
		code = "CONTEXT_BACKFILL_REQUEST_FAILED"
	}
	lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, message)
}

func writeContextManualConsumeError(w http.ResponseWriter, r *http.Request, err error) {
	var remote *contextbackfill.Error
	if !errors.As(err, &remote) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "CONTEXT_CONSUMER_UNAVAILABLE", "Data Platform Context consumer is unavailable")
		return
	}
	status := remote.Status
	code := strings.ToUpper(remote.Code)
	message := remote.Message
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= http.StatusInternalServerError {
		status = http.StatusServiceUnavailable
		code = "CONTEXT_CONSUMER_UNAVAILABLE"
		message = "Data Platform Context consumer is unavailable"
	}
	if code == "" {
		code = "CONTEXT_CONSUMER_REQUEST_FAILED"
	}
	lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, message)
}
