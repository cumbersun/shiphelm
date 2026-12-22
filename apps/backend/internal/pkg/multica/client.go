package multica

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
}
type Resource struct {
	ID               string `json:"id"`
	Slug             string `json:"slug,omitempty"`
	Name             string `json:"name"`
	Title            string `json:"title,omitempty"`
	Archived         bool   `json:"archived,omitempty"`
	RuntimeAvailable bool   `json:"runtime_available,omitempty"`
}
type IssueRequest struct {
	WorkspaceID   string  `json:"-"`
	WorkspaceSlug string  `json:"-"`
	Title         string  `json:"title"`
	Description   string  `json:"description"`
	Status        string  `json:"status"`
	AssigneeType  string  `json:"assignee_type"`
	AssigneeID    string  `json:"assignee_id"`
	ProjectID     *string `json:"project_id"`
	WorkItemID    string  `json:"work_item_id,omitempty"`
	OriginType    string  `json:"origin_type,omitempty"`
	OriginID      string  `json:"origin_id,omitempty"`
	// RequireOrigin is an internal retry policy, never part of the remote protocol.
	RequireOrigin bool `json:"-"`
}
type Issue struct {
	ID            string `json:"id"`
	Identifier    string `json:"identifier"`
	URL           string `json:"url,omitempty"`
	WorkspaceSlug string `json:"workspace_slug,omitempty"`
}
type Error struct {
	Status  int
	Code    string
	Message string
	// PublicMessage contains only a structured upstream message, with request credentials removed.
	PublicMessage string
	Issue         *Issue
}

func (e *Error) Error() string {
	if strings.TrimSpace(e.Message) == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

func NewClient(baseURL string, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid multica base URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("multica base URL must use http or https")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: &http.Client{Timeout: timeout}}, nil
}

func (c *Client) do(ctx context.Context, method, path, token, codriveToken, codriveEnv, requestID string, body any, out any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if codriveToken != "" {
		req.Header.Set("X-Multica-Codrive-Token", codriveToken)
	}
	if codriveEnv != "" {
		req.Header.Set("X-Multica-Codrive-ENV", codriveEnv)
	}
	if requestID != "" {
		req.Header.Set("X-Request-ID", requestID)
	}
	if issue, ok := body.(IssueRequest); ok {
		if issue.WorkspaceID != "" {
			req.Header.Set("X-Workspace-ID", issue.WorkspaceID)
		}
		if issue.WorkspaceSlug != "" {
			req.Header.Set("X-Workspace-Slug", issue.WorkspaceSlug)
		}
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var payload struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Error   string `json:"error"`
			Detail  string `json:"detail"`
			Issue   *Issue `json:"issue"`
		}
		if readErr == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &payload)
		}
		code := payload.Code
		if code == "" {
			code = http.StatusText(resp.StatusCode)
		}
		message := payload.Message
		if message == "" {
			message = payload.Error
		}
		if message == "" {
			message = payload.Detail
		}
		// Diagnostics expose the message, never HTML/JSON bodies or multiline stacks.
		publicMessage := strings.TrimSpace(strings.SplitN(message, "\n", 2)[0])
		if strings.HasPrefix(publicMessage, "<") || strings.HasPrefix(publicMessage, "{") || strings.HasPrefix(publicMessage, "[") {
			publicMessage = ""
		}
		for _, secret := range []string{token, codriveToken} {
			if secret != "" {
				publicMessage = strings.ReplaceAll(publicMessage, secret, "[redacted]")
			}
		}
		if len(publicMessage) > 2048 {
			publicMessage = ""
		}
		if message == "" && readErr == nil {
			message = strings.TrimSpace(string(raw))
		}
		return resp, &Error{Status: resp.StatusCode, Code: code, Message: message, PublicMessage: publicMessage, Issue: payload.Issue}
	}
	if out != nil && resp.Body != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp, fmt.Errorf("decode multica response: %w", err)
		}
	}
	return resp, nil
}

func (c *Client) Workspaces(ctx context.Context, token string) ([]Resource, error) {
	var out []Resource
	_, err := c.do(ctx, http.MethodGet, "/api/workspaces", token, "", "", "", nil, &out)
	return out, err
}
func (c *Client) Projects(ctx context.Context, token, workspaceID string) ([]Resource, error) {
	var envelope struct {
		Projects []Resource `json:"projects"`
	}
	_, err := c.do(ctx, http.MethodGet, "/api/projects?workspace_id="+url.QueryEscape(workspaceID), token, "", "", "", nil, &envelope)
	for i := range envelope.Projects {
		if envelope.Projects[i].Name == "" {
			envelope.Projects[i].Name = envelope.Projects[i].Title
		}
	}
	return envelope.Projects, err
}
func (c *Client) Agents(ctx context.Context, token, workspaceID string) ([]Resource, error) {
	var out []Resource
	_, err := c.do(ctx, http.MethodGet, "/api/agents/lite?workspace_id="+url.QueryEscape(workspaceID), token, "", "", "", nil, &out)
	return out, err
}
func (c *Client) CreateIssue(ctx context.Context, token, codriveToken, codriveEnv, requestID string, input IssueRequest) (Issue, *http.Response, error) {
	var out Issue
	resp, err := c.do(ctx, http.MethodPost, "/api/issues", token, codriveToken, codriveEnv, requestID, input, &out)
	if err != nil && !input.RequireOrigin && input.WorkItemID != "" && input.OriginType != "" && isUnsupportedOriginError(err) {
		// Older Mutica deployments reject the newer Codrive origin contract.
		// Retry only that explicit capability error without origin metadata; all
		// other remote errors remain terminal and preserve their idempotency data.
		fallback := input
		fallback.WorkItemID = ""
		fallback.OriginType = ""
		fallback.OriginID = ""
		out = Issue{}
		resp, err = c.do(ctx, http.MethodPost, "/api/issues", token, codriveToken, codriveEnv, requestID, fallback, &out)
	}
	return out, resp, err
}

func isUnsupportedOriginError(err error) bool {
	var remote *Error
	if !errors.As(err, &remote) {
		return false
	}
	return strings.Contains(strings.ToLower(remote.Message), "unsupported origin_type")
}
