package larkavatar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Enabled            bool
	BaseURL            string
	PluginID           string
	PluginSecret       string
	TimeoutSeconds     int
	RenewBeforeSeconds int
}

type Client struct {
	cfg    Config
	client *http.Client

	mu          sync.Mutex
	token       string
	tokenExpire time.Time
}

type UserData struct {
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
}

func NewClient(cfg Config) *Client {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if cfg.RenewBeforeSeconds <= 0 {
		cfg.RenewBeforeSeconds = 30
	}
	return &Client{cfg: cfg, client: &http.Client{Timeout: timeout}}
}

func (c *Client) Ready() bool {
	return c != nil && c.cfg.Enabled &&
		strings.TrimSpace(c.cfg.BaseURL) != "" &&
		strings.TrimSpace(c.cfg.PluginID) != "" &&
		strings.TrimSpace(c.cfg.PluginSecret) != ""
}

func (c *Client) QueryUsersByEmails(ctx context.Context, emails []string) ([]UserData, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark avatar client not ready")
	}
	normalized := normalizeEmails(emails)
	if len(normalized) == 0 {
		return []UserData{}, nil
	}
	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"emails": normalized})
	if err != nil {
		return nil, fmt.Errorf("marshal avatar query request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.BaseURL, "/")+"/user/query", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Plugin-Token", token)
	req.Header.Set("X-User-Key", "")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark avatar user query: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("lark avatar user query read body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("lark avatar user query http status=%d", resp.StatusCode)
	}
	var out struct {
		ErrCode int        `json:"err_code"`
		ErrMsg  string     `json:"err_msg"`
		Data    []UserData `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("lark avatar user query decode: %w", err)
	}
	if out.ErrCode != 0 {
		return nil, fmt.Errorf("lark avatar user query code=%d msg=%s", out.ErrCode, out.ErrMsg)
	}
	if out.Data == nil {
		return []UserData{}, nil
	}
	return out.Data, nil
}

func (c *Client) QueryAvatarByEmails(ctx context.Context, emails []string) (map[string]string, error) {
	users, err := c.QueryUsersByEmails(ctx, emails)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(users))
	for _, user := range users {
		email := strings.ToLower(strings.TrimSpace(user.Email))
		if email == "" {
			continue
		}
		out[email] = strings.TrimSpace(user.AvatarURL)
	}
	return out, nil
}

func (c *Client) ensureToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	renewWindow := time.Duration(c.cfg.RenewBeforeSeconds) * time.Second
	if c.token != "" && time.Now().Add(renewWindow).Before(c.tokenExpire) {
		return c.token, nil
	}
	token, expireAt, err := c.fetchPluginToken(ctx)
	if err != nil {
		return "", err
	}
	c.token = token
	c.tokenExpire = expireAt
	return c.token, nil
}

func (c *Client) fetchPluginToken(ctx context.Context) (string, time.Time, error) {
	body, err := json.Marshal(map[string]any{
		"plugin_id":     strings.TrimSpace(c.cfg.PluginID),
		"plugin_secret": strings.TrimSpace(c.cfg.PluginSecret),
		"type":          2,
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("marshal plugin token request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.BaseURL, "/")+"/authen/plugin_token", bytes.NewReader(body))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("fetch plugin token: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("fetch plugin token read body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", time.Time{}, fmt.Errorf("fetch plugin token http status=%d", resp.StatusCode)
	}
	var out struct {
		Error struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		} `json:"error"`
		Data struct {
			Token      string `json:"token"`
			ExpireTime int64  `json:"expire_time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", time.Time{}, fmt.Errorf("decode plugin token response: %w", err)
	}
	if out.Error.Code != 0 {
		return "", time.Time{}, fmt.Errorf("fetch plugin token code=%d msg=%s", out.Error.Code, out.Error.Msg)
	}
	token := strings.TrimSpace(out.Data.Token)
	if token == "" {
		return "", time.Time{}, fmt.Errorf("fetch plugin token returned empty token")
	}
	expireAt := time.Unix(out.Data.ExpireTime, 0)
	if out.Data.ExpireTime <= 0 {
		expireAt = time.Now().Add(30 * time.Minute)
	}
	return token, expireAt, nil
}

func normalizeEmails(emails []string) []string {
	seen := make(map[string]struct{}, len(emails))
	out := make([]string, 0, len(emails))
	for _, email := range emails {
		email = strings.ToLower(strings.TrimSpace(email))
		if email == "" {
			continue
		}
		if _, ok := seen[email]; ok {
			continue
		}
		seen[email] = struct{}{}
		out = append(out, email)
	}
	return out
}
