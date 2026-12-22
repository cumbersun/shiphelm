package transflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
)

type ErrorKind string

const (
	ErrorTimeout     ErrorKind = "TIMEOUT"
	ErrorBadResponse ErrorKind = "BAD_RESPONSE"
	ErrorUnavailable ErrorKind = "UNAVAILABLE"
	ErrorBusiness    ErrorKind = "BUSINESS"
)

type ClientError struct {
	Kind       ErrorKind
	HTTPStatus int
	Code       string
	Message    string
	Err        error
}

func (e *ClientError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return string(e.Kind)
}

func (e *ClientError) Unwrap() error { return e.Err }

type ClientConfig struct {
	BaseURL        string
	AccessToken    string
	ConnectTimeout time.Duration
	RequestTimeout time.Duration
	RetryBackoff   time.Duration
}

type Client struct {
	baseURL        *url.URL
	accessToken    string
	httpClient     *http.Client
	requestTimeout time.Duration
	retryBackoff   time.Duration
}

func NewClient(cfg ClientConfig) (*Client, error) {
	baseURL, err := url.Parse(strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"))
	if err != nil || baseURL.Scheme == "" || baseURL.Host == "" {
		return nil, errors.New("Transflow APIBaseURL must be an absolute URL")
	}
	if baseURL.Scheme != "https" && baseURL.Hostname() != "127.0.0.1" && baseURL.Hostname() != "localhost" {
		return nil, errors.New("Transflow APIBaseURL must use HTTPS")
	}
	if strings.TrimSpace(cfg.AccessToken) == "" {
		return nil, errors.New("Transflow outbound access token is required")
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = time.Second
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 3 * time.Second
	}
	if cfg.RetryBackoff <= 0 {
		cfg.RetryBackoff = 100 * time.Millisecond
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: cfg.ConnectTimeout, KeepAlive: 30 * time.Second}).DialContext
	return &Client{
		baseURL:     baseURL,
		accessToken: strings.TrimSpace(cfg.AccessToken),
		httpClient: &http.Client{Transport: transport, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("Transflow redirects are disabled")
		}},
		requestTimeout: cfg.RequestTimeout,
		retryBackoff:   cfg.RetryBackoff,
	}, nil
}

func (c *Client) List(ctx context.Context, requirementID string, page, pageSize int) (ListResult, error) {
	query := url.Values{
		"requirementId": {requirementID},
		"page":          {strconv.Itoa(page)},
		"pageSize":      {strconv.Itoa(pageSize)},
	}
	var response translationTaskListResponse
	err := c.doOriginJSON(ctx, http.MethodGet, "/api/translation-tasks?"+query.Encode(), nil, &response, true)
	result := response.toListResult()
	if err == nil && !validListResult(result, page, pageSize, c.baseURL.Hostname()) {
		return ListResult{}, &ClientError{Kind: ErrorBadResponse, Message: "invalid Transflow list response"}
	}
	return result, err
}

func (c *Client) Link(ctx context.Context, orderID, requirementURL string) (RelationResult, error) {
	return c.writeRelation(ctx, http.MethodPut, orderID, map[string]string{"requirementUrl": requirementURL})
}

func (c *Client) Unlink(ctx context.Context, orderID string) (RelationResult, error) {
	return c.writeRelation(ctx, http.MethodDelete, orderID, nil)
}

func (c *Client) writeRelation(ctx context.Context, method, orderID string, input any) (RelationResult, error) {
	path := "/api/translation-tasks/" + url.PathEscape(orderID) + "/requirement"
	var result RelationResult
	err := c.doOriginJSON(ctx, method, path, input, &result, false)
	if err == nil && (result.Task.ID == "" || result.Task.ID != orderID) {
		return RelationResult{}, &ClientError{Kind: ErrorBadResponse, Message: "invalid Transflow relation response"}
	}
	return result, err
}

func validListResult(result ListResult, page, pageSize int, allowedHost string) bool {
	if result.Pagination.Page != page || result.Pagination.PageSize != pageSize || result.Pagination.TotalItems < 0 || result.Pagination.TotalPages < 0 {
		return false
	}
	for _, item := range result.Items {
		if !ValidIdentifier(item.OrderID, 128) || !ValidIdentifier(item.TaskTitle, 512) ||
			!ValidIdentifier(item.Status.Code, 64) || !ValidIdentifier(item.Status.Name, 128) ||
			!ValidIdentifier(item.TaskType.Code, 64) || !ValidIdentifier(item.TaskType.Name, 128) || item.CreatedAt.IsZero() {
			return false
		}
		if item.DetailURL != "" && validateDetailURL(item.DetailURL, allowedHost) != nil {
			return false
		}
		if item.MCMOwner != nil && item.MCMOwner.UserKey == "" && item.MCMOwner.OpenID == "" && item.MCMOwner.Name == "" {
			return false
		}
	}
	return true
}

type translationTaskListResponse struct {
	Tasks      []translationTask `json:"tasks"`
	Total      int64             `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"pageSize"`
	TotalPages int               `json:"totalPages"`
}

type translationTask struct {
	ID                string `json:"_id"`
	Name              string `json:"name"`
	TaskType          int    `json:"taskType"`
	TaskTypeLabel     string `json:"taskTypeLabel"`
	Status            int    `json:"status"`
	StatusLabel       string `json:"statusLabel"`
	RequirementSource string `json:"requirementSource"`
	RequirementID     string `json:"requirementId"`
	RequirementURL    string `json:"requirementUrl"`
	MCMOwner          string `json:"mcmOwner"`
	MCMOpenID         string `json:"mcmOpenId"`
	MCMName           string `json:"mcmName"`
	Creator           string `json:"creator"`
	Deadline          *int64 `json:"deadline"`
	DetailURL         string `json:"detailUrl"`
	CreateTime        int64  `json:"createTime"`
}

func (response translationTaskListResponse) toListResult() ListResult {
	items := make([]ListItem, 0, len(response.Tasks))
	for _, task := range response.Tasks {
		var deadline *time.Time
		if task.Deadline != nil && *task.Deadline > 0 {
			value := time.UnixMilli(*task.Deadline).UTC()
			deadline = &value
		}
		var mcmOwner *OrderUser
		if userKey := strings.TrimSpace(task.MCMOwner); userKey != "" {
			mcmOwner = &OrderUser{UserKey: userKey}
		} else if task.MCMOpenID != "" || task.MCMName != "" {
			mcmOwner = &OrderUser{OpenID: task.MCMOpenID, Name: task.MCMName}
		}
		items = append(items, ListItem{
			OrderID: task.ID, TaskTitle: task.Name,
			TaskType:         NamedCode{Code: positiveNumericCode(task.TaskType), Name: translationTaskTypeLabel(task.TaskType, task.TaskTypeLabel)},
			Status:           NamedCode{Code: positiveNumericCode(task.Status), Name: translationTaskStatusLabel(task.Status, task.TaskType, task.StatusLabel)},
			ExpectedDeadline: deadline, MCMOwner: mcmOwner, Creator: task.Creator,
			RequirementSource: task.RequirementSource, RequirementID: task.RequirementID, RequirementURL: task.RequirementURL,
			DetailURL: task.DetailURL, CreatedAt: unixMilliTime(task.CreateTime),
		})
	}
	return ListResult{
		Items: items,
		Pagination: Pagination{
			Page: response.Page, PageSize: response.PageSize, TotalItems: response.Total,
			TotalPages: response.TotalPages, HasNext: response.Page < response.TotalPages,
		},
	}
}

func positiveNumericCode(value int) string {
	if value <= 0 {
		return ""
	}
	return strconv.Itoa(value)
}

func unixMilliTime(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(value).UTC()
}

func translationTaskTypeLabel(taskType int, supplied string) string {
	if label := strings.TrimSpace(supplied); label != "" {
		return label
	}
	switch taskType {
	case 1:
		return "中译英"
	case 2:
		return "英译多"
	case 3:
		return "英译中"
	case 4:
		return "英文审核"
	default:
		return fmt.Sprintf("类型 %d", taskType)
	}
}

func translationTaskStatusLabel(status, taskType int, supplied string) string {
	if label := strings.TrimSpace(supplied); label != "" {
		return label
	}
	switch status {
	case 1:
		return "词条待添加"
	case 19:
		return "MCM待认领"
	case 2:
		return "已认领待翻译"
	case 20:
		if taskType == 4 {
			return "英文审核中"
		}
		return "OPT翻译中"
	case 21:
		if taskType == 4 {
			return "英文审核待验收"
		}
		return "OPT翻译完成"
	case 3:
		return "翻译中"
	case 4:
		if taskType == 2 {
			return "英译多已完成"
		}
		return "待验收"
	case 5:
		return "已完成"
	case 7:
		return "驳回待处理"
	case 6:
		return "已终止"
	case 22:
		return "初始化中"
	case 23:
		return "初始化失败"
	default:
		return fmt.Sprintf("状态 %d", status)
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, input, output any, retry bool) error {
	return c.doJSONAt(ctx, method, path, input, output, retry, false)
}

func (c *Client) doOriginJSON(ctx context.Context, method, path string, input, output any, retry bool) error {
	return c.doJSONAt(ctx, method, path, input, output, retry, true)
}

func (c *Client) doJSONAt(ctx context.Context, method, path string, input, output any, retry, useOriginPath bool) error {
	var body []byte
	var err error
	if input != nil {
		body, err = json.Marshal(input)
		if err != nil {
			return err
		}
	}
	attempts := 1
	if retry {
		attempts = 3
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(c.retryBackoff * time.Duration(attempt))
			select {
			case <-ctx.Done():
				timer.Stop()
				return &ClientError{Kind: ErrorTimeout, Err: ctx.Err()}
			case <-timer.C:
			}
		}
		lastErr = c.doJSONOnce(ctx, method, path, body, output, useOriginPath)
		if lastErr == nil || !retryableClientError(lastErr) {
			return lastErr
		}
	}
	return lastErr
}

func (c *Client) doJSONOnce(ctx context.Context, method, path string, body []byte, output any, useOriginPath bool) error {
	started := time.Now()
	statusCode := 0
	defer func() { metrics.ObserveTransflowHTTP(clientOperation(method, path), statusCode, time.Since(started)) }()
	requestCtx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	defer cancel()

	target := *c.baseURL
	target.Path = strings.SplitN(path, "?", 2)[0]
	if !useOriginPath {
		target.Path = strings.TrimRight(c.baseURL.Path, "/") + target.Path
	}
	if parts := strings.SplitN(path, "?", 2); len(parts) == 2 {
		target.RawQuery = parts[1]
	}
	req, err := http.NewRequestWithContext(requestCtx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
			return &ClientError{Kind: ErrorTimeout, Err: err}
		}
		return &ClientError{Kind: ErrorUnavailable, Err: err}
	}
	statusCode = resp.StatusCode
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return &ClientError{Kind: ErrorBadResponse, Err: err}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		business := struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Error   string `json:"error"`
		}{}
		_ = json.Unmarshal(payload, &business)
		if business.Message == "" {
			business.Message = business.Error
		}
		kind := ErrorBusiness
		if resp.StatusCode >= 500 {
			kind = ErrorUnavailable
		}
		return &ClientError{Kind: kind, HTTPStatus: resp.StatusCode, Code: business.Code, Message: business.Message}
	}
	if output == nil {
		return nil
	}
	if err := decodePayload(payload, output); err != nil {
		return &ClientError{Kind: ErrorBadResponse, HTTPStatus: resp.StatusCode, Err: err}
	}
	return nil
}

func clientOperation(method, path string) string {
	switch {
	case method == http.MethodGet:
		return "F1_LIST"
	case method == http.MethodPut:
		return "F2_LINK"
	case method == http.MethodDelete:
		return "F3_UNLINK"
	default:
		return "UNKNOWN"
	}
}

func decodePayload(payload []byte, output any) error {
	var wrapped struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(payload, &wrapped); err != nil {
		return fmt.Errorf("decode Transflow response: %w", err)
	}
	if len(wrapped.Data) > 0 && string(wrapped.Data) != "null" {
		return json.Unmarshal(wrapped.Data, output)
	}
	return json.Unmarshal(payload, output)
}

func retryableClientError(err error) bool {
	var clientErr *ClientError
	if !errors.As(err, &clientErr) {
		return false
	}
	return clientErr.Kind == ErrorTimeout || clientErr.Kind == ErrorUnavailable
}
