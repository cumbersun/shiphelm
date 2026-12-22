package contextbackfill

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	jobsPath          = "/internal/admin/data/backfill-jobs"
	fileFailuresPath  = "/internal/admin/data/context/file-failures"
	manualConsumePath = "/internal/dev/context/consume"
)

type JobType string

const (
	JobTypeMongoContextSearch JobType = "mongo-context-search"
	JobTypeS3History          JobType = "s3-history"
	JobTypeS3Reconcile        JobType = "s3-reconcile"
)

type CreateRequest struct {
	Type    JobType         `json:"type"`
	Options json.RawMessage `json:"options"`
}

func (r CreateRequest) Validate() error {
	switch r.Type {
	case JobTypeMongoContextSearch, JobTypeS3History, JobTypeS3Reconcile:
	default:
		return fmt.Errorf("unsupported Context backfill job type %q", r.Type)
	}
	if len(r.Options) == 0 || !json.Valid(r.Options) {
		return errors.New("options must be a valid JSON object")
	}
	var options map[string]any
	if err := json.Unmarshal(r.Options, &options); err != nil || options == nil {
		return errors.New("options must be a valid JSON object")
	}
	return nil
}

type Job struct {
	ID          string          `json:"id"`
	Type        string          `json:"type,omitempty"`
	Status      string          `json:"status"`
	Options     json.RawMessage `json:"options,omitempty"`
	Progress    json.RawMessage `json:"progress,omitempty"`
	RequestedBy string          `json:"requested_by,omitempty"`
	Attempts    int             `json:"attempts,omitempty"`
	WorkerID    string          `json:"worker_id,omitempty"`
	Error       string          `json:"error,omitempty"`
	CreatedAt   string          `json:"created_at,omitempty"`
	UpdatedAt   string          `json:"updated_at,omitempty"`
	StartedAt   *string         `json:"started_at,omitempty"`
	FinishedAt  *string         `json:"finished_at,omitempty"`
}

type JobList struct {
	Items []Job `json:"items"`
}

type ConsumeResult struct {
	Handled     bool   `json:"handled"`
	Outcome     string `json:"outcome"`
	Stream      string `json:"stream"`
	SourceTopic string `json:"source_topic,omitempty"`
	Key         string `json:"key,omitempty"`
	EventID     string `json:"event_id,omitempty"`
	TraceID     string `json:"trace_id,omitempty"`
	ObjectType  string `json:"object_type,omitempty"`
	ObjectID    string `json:"object_id,omitempty"`
}

type FileFailureQuery struct {
	Statuses   []string
	SourceType string
	SourceID   string
	Limit      int
	Offset     int64
}

func (q FileFailureQuery) Validate() error {
	if q.Limit < 1 || q.Limit > 500 {
		return errors.New("file failure limit must be between 1 and 500")
	}
	if q.Offset < 0 || q.Offset > 100_000 {
		return errors.New("file failure offset must be between 0 and 100000")
	}
	for _, status := range q.Statuses {
		switch strings.ToUpper(strings.TrimSpace(status)) {
		case "PROCESSING", "READY", "FAILED", "DELETED", "UNSUPPORTED":
		default:
			return fmt.Errorf("unsupported file status %q", status)
		}
	}
	if sourceType := strings.TrimSpace(q.SourceType); sourceType != "" && sourceType != "task_artifact" && sourceType != "requirement_asset" {
		return errors.New("source_type must be task_artifact or requirement_asset")
	}
	if len(strings.TrimSpace(q.SourceID)) > 256 {
		return errors.New("source_id cannot exceed 256 characters")
	}
	return nil
}

type FileFailure struct {
	NamespaceID       string `json:"namespace_id"`
	SourceType        string `json:"source_type"`
	SourceID          string `json:"source_id"`
	RequirementID     string `json:"requirement_id,omitempty"`
	Title             string `json:"title,omitempty"`
	Status            string `json:"status"`
	ErrorCode         string `json:"error_code,omitempty"`
	ErrorMessage      string `json:"error_message,omitempty"`
	ActiveParseID     string `json:"active_parse_id,omitempty"`
	ProcessingParseID string `json:"processing_parse_id,omitempty"`
	ParserVersion     int    `json:"parser_version"`
	NormalizerVersion int    `json:"normalizer_version"`
	TokenizerVersion  int    `json:"tokenizer_version"`
	ChunkCount        int    `json:"chunk_count"`
	ActiveChunkCount  int64  `json:"active_chunk_count"`
	ChunkCountMatches bool   `json:"chunk_count_matches"`
	LineCount         int    `json:"line_count"`
	UpdatedAt         string `json:"updated_at"`
}

type FileFailurePage struct {
	Items   []FileFailure `json:"items"`
	Limit   int           `json:"limit"`
	Offset  int64         `json:"offset"`
	Total   int64         `json:"total"`
	HasMore bool          `json:"has_more"`
}

type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if strings.TrimSpace(e.Message) == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

func NewClient(baseURL, token string, timeout time.Duration) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("invalid Data Platform backfill base URL")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("Data Platform backfill token is required")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{baseURL: baseURL, token: token, httpClient: &http.Client{Timeout: timeout}}, nil
}

func (c *Client) CreateJob(ctx context.Context, input CreateRequest, idempotencyKey, requestedBy string) (Job, error) {
	if err := input.Validate(); err != nil {
		return Job{}, err
	}
	body, err := json.Marshal(input)
	if err != nil {
		return Job{}, err
	}
	request, err := c.newRequest(ctx, http.MethodPost, jobsPath, bytes.NewReader(body))
	if err != nil {
		return Job{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	if value := strings.TrimSpace(idempotencyKey); value != "" {
		request.Header.Set("Idempotency-Key", value)
	}
	if value := strings.TrimSpace(requestedBy); value != "" {
		request.Header.Set("X-Requested-By", value)
	}
	return c.do(request)
}

func (c *Client) GetJob(ctx context.Context, jobID string) (Job, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" || strings.Contains(jobID, "/") {
		return Job{}, errors.New("backfill job ID is required")
	}
	request, err := c.newRequest(ctx, http.MethodGet, jobsPath+"/"+url.PathEscape(jobID), nil)
	if err != nil {
		return Job{}, err
	}
	return c.do(request)
}

func (c *Client) ListJobs(ctx context.Context, limit int) (JobList, error) {
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return JobList{}, errors.New("backfill job list limit must be between 1 and 100")
	}
	request, err := c.newRequest(ctx, http.MethodGet, jobsPath+"?limit="+strconv.Itoa(limit), nil)
	if err != nil {
		return JobList{}, err
	}
	var jobs JobList
	if err := c.doJSON(request, &jobs); err != nil {
		return JobList{}, err
	}
	if jobs.Items == nil {
		jobs.Items = []Job{}
	}
	return jobs, nil
}

func (c *Client) ListFileFailures(ctx context.Context, query FileFailureQuery) (FileFailurePage, error) {
	if err := query.Validate(); err != nil {
		return FileFailurePage{}, err
	}
	values := url.Values{}
	for _, status := range query.Statuses {
		values.Add("status", strings.ToUpper(strings.TrimSpace(status)))
	}
	if sourceType := strings.TrimSpace(query.SourceType); sourceType != "" {
		values.Set("source_type", sourceType)
	}
	if sourceID := strings.TrimSpace(query.SourceID); sourceID != "" {
		values.Set("source_id", sourceID)
	}
	values.Set("limit", strconv.Itoa(query.Limit))
	values.Set("offset", strconv.FormatInt(query.Offset, 10))
	request, err := c.newRequest(ctx, http.MethodGet, fileFailuresPath+"?"+values.Encode(), nil)
	if err != nil {
		return FileFailurePage{}, err
	}
	var page FileFailurePage
	if err := c.doJSON(request, &page); err != nil {
		return FileFailurePage{}, err
	}
	if page.Items == nil {
		page.Items = []FileFailure{}
	}
	return page, nil
}

func (c *Client) ConsumeContext(ctx context.Context, event io.Reader, kafkaKey string) (ConsumeResult, error) {
	request, err := c.newRequest(ctx, http.MethodPost, manualConsumePath, event)
	if err != nil {
		return ConsumeResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	if value := strings.TrimSpace(kafkaKey); value != "" {
		request.Header.Set("X-Kafka-Key", value)
	}
	var result ConsumeResult
	if err := c.doJSON(request, &result); err != nil {
		return ConsumeResult{}, err
	}
	return result, nil
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	return request, nil
}

func (c *Client) do(request *http.Request) (Job, error) {
	var job Job
	if err := c.doJSON(request, &job); err != nil {
		return Job{}, err
	}
	if strings.TrimSpace(job.ID) == "" || strings.TrimSpace(job.Status) == "" {
		return Job{}, errors.New("Data Platform backfill response is missing job identity or status")
	}
	return job, nil
}

func (c *Client) doJSON(request *http.Request, target any) error {
	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return fmt.Errorf("read Data Platform backfill response: %w", readErr)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		var payload struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &payload)
		if payload.Code == "" {
			payload.Code = "data_platform_request_failed"
		}
		if payload.Message == "" {
			payload.Message = http.StatusText(response.StatusCode)
		}
		return &Error{Status: response.StatusCode, Code: payload.Code, Message: payload.Message}
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode Data Platform backfill response: %w", err)
	}
	return nil
}
