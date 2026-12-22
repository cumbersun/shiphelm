// Package larkopenapi 封装飞书 Open API（tenant_access_token + contact/v3），
// 与现有 larkuserdetail 网关并列，职责仅限协议适配，不做业务编排。
package larkopenapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/singleflight"
)

type Config struct {
	Enabled            bool
	BaseURL            string
	AppID              string
	AppSecret          string
	TimeoutSeconds     int
	RenewBeforeSeconds int
	DefaultDeptIDType  string
	DefaultUserIDType  string
	MaxPageSize        int
	// TaskReadIntervalMillis paces task GETs across this app client. Zero uses
	// a conservative 200ms budget; this is not the vendor's advertised quota.
	TaskReadIntervalMillis int
	// TaskCreateIntervalMillis spaces Task create POSTs for this Abee client.
	// Zero leaves create pacing disabled.
	TaskCreateIntervalMillis int
}

type deptCacheEntry struct {
	items   []DepartmentUser
	expires time.Time
}

const defaultDeptCacheTTL = 1 * time.Hour

type Client struct {
	botIdentityMu    sync.Mutex
	botIdentityID    string
	botIdentityUntil time.Time
	cfg              Config
	client           *http.Client
	messageReads     singleflight.Group
	historyReads     singleflight.Group

	mu          sync.Mutex
	token       string
	tokenExpire time.Time

	deptMu           sync.RWMutex
	deptCache        map[string]*deptCacheEntry
	taskReadGate     chan struct{}
	taskReadMu       sync.Mutex
	taskReadNext     time.Time
	taskReadCooldown time.Time
	taskCreateGate   chan struct{}
	taskCreateNext   time.Time
}

func NewClient(cfg Config) *Client {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if cfg.MaxPageSize <= 0 || cfg.MaxPageSize > 50 {
		cfg.MaxPageSize = 50
	}
	if cfg.DefaultDeptIDType == "" {
		cfg.DefaultDeptIDType = "department_id"
	}
	if cfg.DefaultUserIDType == "" {
		cfg.DefaultUserIDType = "user_id"
	}
	if cfg.RenewBeforeSeconds <= 0 {
		cfg.RenewBeforeSeconds = 600
	}
	if cfg.TaskReadIntervalMillis <= 0 {
		cfg.TaskReadIntervalMillis = 200
	}
	return &Client{
		cfg:            cfg,
		client:         &http.Client{Timeout: timeout},
		deptCache:      make(map[string]*deptCacheEntry),
		taskReadGate:   make(chan struct{}, 1),
		taskCreateGate: make(chan struct{}, 1),
	}
}

func (c *Client) Ready() bool {
	return c != nil && c.cfg.Enabled &&
		strings.TrimSpace(c.cfg.BaseURL) != "" &&
		strings.TrimSpace(c.cfg.AppID) != "" &&
		strings.TrimSpace(c.cfg.AppSecret) != ""
}

// MessageSenderIdentity is the non-secret identity used by durable message intents.
func (c *Client) MessageSenderIdentity() (appID, baseURL string) {
	return c.cfg.AppID, c.cfg.BaseURL
}

// DepartmentUser is the minimal user snapshot needed by resource-pool sync.
// UserID is the stable tenant user identifier; OpenID remains available for
// deployments whose configured user_id_type is open_id.

// GetDocumentTitle reads only the metadata needed to label a shared document.
func (c *Client) GetDocumentTitle(ctx context.Context, documentID string) (string, error) {
	if !c.Ready() {
		return "", fmt.Errorf("lark open api client not ready")
	}
	if strings.TrimSpace(documentID) == "" {
		return "", fmt.Errorf("lark document id is empty")
	}
	token, err := c.ensureToken(ctx)
	if err != nil {
		return "", fmt.Errorf("get tenant_access_token: %w", err)
	}
	reqURL := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/docx/v1/documents/" + url.PathEscape(documentID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("lark get document request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Document struct {
				Title string `json:"title"`
			} `json:"document"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("lark get document decode: %w", err)
	}
	if resp.StatusCode != http.StatusOK || result.Code != 0 {
		return "", fmt.Errorf("lark get document status=%d code=%d", resp.StatusCode, result.Code)
	}
	return strings.TrimSpace(result.Data.Document.Title), nil
}

// DepartmentUser 是 find_by_department 接口返回的最小字段集。
type DepartmentUser struct {
	Name             string `json:"name"`
	EnName           string `json:"en_name,omitempty"`
	OpenID           string `json:"open_id,omitempty"`
	UserID           string `json:"user_id,omitempty"`
	TenantID         string `json:"tenant_id,omitempty"`
	Role             string `json:"job_title,omitempty"`
	EmploymentStatus string `json:"status,omitempty"`
}

// ListSubDepartments returns direct children. An empty result is a valid leaf.
func (c *Client) ListSubDepartments(ctx context.Context, departmentID string) ([]string, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	pageToken := ""
	var ids []string
	pages := 0
	for {
		token, err := c.ensureToken(ctx)
		if err != nil {
			return nil, fmt.Errorf("get tenant_access_token: %w", err)
		}
		params := url.Values{}
		params.Set("parent_department_id", departmentID)
		params.Set("department_id_type", c.cfg.DefaultDeptIDType)
		params.Set("fetch_child", "false")
		params.Set("page_size", strconv.Itoa(c.cfg.MaxPageSize))
		if pageToken != "" {
			params.Set("page_token", pageToken)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/open-apis/contact/v3/departments?%s", strings.TrimRight(c.cfg.BaseURL, "/"), params.Encode()), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := c.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("lark departments request: %w", &larkTransportError{cause: err})
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		var result struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				Items []struct {
					ID string `json:"department_id"`
				} `json:"items"`
				HasMore   bool   `json:"has_more"`
				PageToken string `json:"page_token"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("lark departments unmarshal: %w", err)
		}
		if result.Code != 0 {
			return nil, fmt.Errorf("lark departments code=%d", result.Code)
		}
		pages++
		logx.WithContext(ctx).Infof("lark subdepartments page parent_department_id=%s department_id_type=%s page=%d items=%d has_more=%t", departmentID, c.cfg.DefaultDeptIDType, pages, len(result.Data.Items), result.Data.HasMore)
		for _, item := range result.Data.Items {
			if strings.TrimSpace(item.ID) != "" {
				ids = append(ids, item.ID)
			}
		}
		if !result.Data.HasMore || result.Data.PageToken == "" {
			return ids, nil
		}
		pageToken = result.Data.PageToken
	}
}

// FindUsersByDepartment 按部门拉取成员（带进程内缓存，TTL 1h）。
func (c *Client) FindUsersByDepartment(ctx context.Context, departmentID string) ([]DepartmentUser, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}

	// 读缓存
	if cached := c.getDeptCache(departmentID); cached != nil {
		logx.WithContext(ctx).Infof("lark department users cache hit department_id=%s users=%d", departmentID, len(cached))
		return cached, nil
	}

	// 未命中缓存，调 API
	logx.WithContext(ctx).Infof("lark department users cache miss department_id=%s", departmentID)
	var allItems []DepartmentUser
	pageToken := ""
	const maxTotal = 2000
	pages := 0

	for {
		items, nextToken, hasMore, err := c.findUsersByDepartmentPage(ctx, departmentID, pageToken)
		if err != nil {
			logx.WithContext(ctx).Errorf("lark department users fetch failed department_id=%s pages=%d users=%d: %v", departmentID, pages, len(allItems), err)
			return nil, err
		}
		pages++
		allItems = append(allItems, items...)
		if len(allItems) >= maxTotal && hasMore && nextToken != "" {
			logx.WithContext(ctx).Errorf("lark department users reached pagination limit department_id=%s pages=%d users=%d max_total=%d has_more=true", departmentID, pages, len(allItems), maxTotal)
		}
		if !hasMore || nextToken == "" || len(allItems) >= maxTotal {
			break
		}
		pageToken = nextToken
	}

	// 写入缓存
	c.setDeptCache(departmentID, allItems)
	logx.WithContext(ctx).Infof("lark department users loaded department_id=%s cache=miss pages=%d users=%d", departmentID, pages, len(allItems))

	return allItems, nil
}

func (c *Client) getDeptCache(departmentID string) []DepartmentUser {
	c.deptMu.RLock()
	defer c.deptMu.RUnlock()
	entry, ok := c.deptCache[departmentID]
	if !ok || entry == nil {
		return nil
	}
	if time.Now().After(entry.expires) {
		return nil
	}
	result := make([]DepartmentUser, len(entry.items))
	copy(result, entry.items)
	return result
}

func (c *Client) setDeptCache(departmentID string, items []DepartmentUser) {
	cached := make([]DepartmentUser, len(items))
	copy(cached, items)
	c.deptMu.Lock()
	c.deptCache[departmentID] = &deptCacheEntry{
		items:   cached,
		expires: time.Now().Add(defaultDeptCacheTTL),
	}
	c.deptMu.Unlock()
}

func (c *Client) findUsersByDepartmentPage(ctx context.Context, departmentID, pageToken string) ([]DepartmentUser, string, bool, error) {
	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, "", false, fmt.Errorf("get tenant_access_token: %w", err)
	}

	params := url.Values{}
	params.Set("department_id", departmentID)
	params.Set("department_id_type", c.cfg.DefaultDeptIDType)
	params.Set("user_id_type", c.cfg.DefaultUserIDType)
	params.Set("page_size", strconv.Itoa(c.cfg.MaxPageSize))
	if pageToken != "" {
		params.Set("page_token", pageToken)
	}

	reqURL := fmt.Sprintf("%s/open-apis/contact/v3/users/find_by_department?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", false, fmt.Errorf("lark find_by_department request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", false, fmt.Errorf("lark find_by_department read body: %w", err)
	}

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			HasMore   bool             `json:"has_more"`
			PageToken string           `json:"page_token"`
			Items     []DepartmentUser `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, "", false, fmt.Errorf("lark find_by_department unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] find_by_department code=%d dept=%s",
			result.Code, departmentID)
		return nil, "", false, fmt.Errorf("lark find_by_department code=%d", result.Code)
	}

	return result.Data.Items, result.Data.PageToken, result.Data.HasMore, nil
}

func (c *Client) ensureToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	renewWindow := time.Duration(c.cfg.RenewBeforeSeconds) * time.Second
	if c.token != "" && time.Now().Add(renewWindow).Before(c.tokenExpire) {
		return c.token, nil
	}

	token, expire, err := c.fetchTenantAccessToken(ctx)
	if err != nil {
		return "", err
	}
	c.token = token
	c.tokenExpire = time.Now().Add(time.Duration(expire) * time.Second)
	return c.token, nil
}

// sendMsgResponse 飞书 im/v1/messages 接口响应（最小字段集）。
type sendMsgResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		MessageID string `json:"message_id"`
	} `json:"data"`
}

// SendMessage 通过飞书 Open API 向指定用户发送私信。
// receiveIDType 可选 user_id / open_id / union_id / email / chat_id。
// content 为消息体 JSON 字符串，格式取决于 msg_type（interactive / post / text）。
func (c *Client) SendMessage(ctx context.Context, receiveID, receiveIDType, msgType, content string) error {
	_, err := c.SendMessageWithUUID(ctx, receiveID, receiveIDType, msgType, content, uuid.NewString())
	return err
}

// SendMessageWithUUID sends with a caller-owned durable intent ID and returns
// Lark's message_id for later send reconciliation.
func (c *Client) SendMessageWithUUID(ctx context.Context, receiveID, receiveIDType, msgType, content, intentID string) (string, error) {
	if !c.Ready() {
		return "", fmt.Errorf("lark open api client not ready")
	}
	intentID = strings.TrimSpace(intentID)
	if intentID == "" {
		return "", fmt.Errorf("lark send message intent id is required")
	}
	if strings.TrimSpace(receiveIDType) == "" {
		receiveIDType = "user_id"
	}

	reqURL := fmt.Sprintf("%s/open-apis/im/v1/messages?receive_id_type=%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.QueryEscape(receiveIDType))

	return c.sendMessageWithReceipt(ctx, reqURL, msgType, intentID, map[string]any{
		"receive_id": receiveID,
		"msg_type":   msgType,
		"content":    content,
		"uuid":       intentID,
	})
}

func (c *Client) sendMessageWithReceipt(ctx context.Context, reqURL, msgType, intentID string, payload map[string]any) (string, error) {
	token, err := c.ensureToken(ctx)
	if err != nil {
		return "", fmt.Errorf("get tenant_access_token: %w", err)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("lark send message marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("lark send message new request: %w", &larkTransportError{cause: err})
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("lark send message http: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("lark send message read body: %w", err)
	}
	// Only a structured, documented refusal permits a later resend.
	var refusal struct {
		Code int `json:"code"`
	}
	if json.Unmarshal(respBody, &refusal) == nil {
		if (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusTooManyRequests) && refusal.Code == 99991400 {
			return "", &MessageRateLimitError{RetryAfterSeconds: todoRateLimitDelay(resp.Header)}
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusBadRequest {
			switch refusal.Code {
			case 230002, 230018, 230027: // Bot absent, group restricts sending, or permission missing.
				return "", &MessageRejectionError{code: refusal.Code}
			}
		}
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("lark send message status=%d", resp.StatusCode)
	}

	var result sendMsgResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("lark send message unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] SendMessage code=%d intent_id=%s msg_type=%s",
			result.Code, intentID, msgType)
		return "", fmt.Errorf("lark send message code=%d", result.Code)
	}
	if strings.TrimSpace(result.Data.MessageID) == "" {
		return "", fmt.Errorf("lark send message response is missing message_id")
	}
	return result.Data.MessageID, nil
}

func (c *Client) fetchTenantAccessToken(ctx context.Context) (string, int, error) {
	reqURL := fmt.Sprintf("%s/open-apis/auth/v3/tenant_access_token/internal",
		strings.TrimRight(c.cfg.BaseURL, "/"))

	payload := fmt.Sprintf(`{"app_id":"%s","app_secret":"%s"}`, c.cfg.AppID, c.cfg.AppSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, strings.NewReader(payload))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("lark tenant_access_token request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", 0, fmt.Errorf("lark tenant_access_token read body: %w", err)
	}

	var result struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", 0, fmt.Errorf("lark tenant_access_token unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] tenant_access_token code=%d", result.Code)
		return "", 0, fmt.Errorf("lark tenant_access_token code=%d", result.Code)
	}
	if result.TenantAccessToken == "" {
		return "", 0, fmt.Errorf("lark tenant_access_token is empty")
	}

	return result.TenantAccessToken, result.Expire, nil
}
