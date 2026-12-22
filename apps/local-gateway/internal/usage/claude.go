package usage

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	claudeUsageURL    = "https://api.anthropic.com/api/oauth/usage"
	claudeRefreshURL  = "https://console.anthropic.com/v1/oauth/token"
	claudeOAuthClient = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	claudeBetaHeader  = "oauth-2025-04-20"
)

var (
	claudeCache       ProviderSnapshot
	claudeCacheAt     time.Time
	claudeCacheMu     sync.Mutex
	claudeCacheTTL    = 5 * time.Minute
	claudeHTTPClient  = &http.Client{Timeout: 15 * time.Second}
	claudeTokenCache  string
	claudeTokenExpiry time.Time
	claudeCredsCache  *ClaudeCreds
)

func probeClaude() ProviderSnapshot {
	claudeCacheMu.Lock()
	if claudeCache.Available && time.Since(claudeCacheAt) < claudeCacheTTL {
		snap := claudeCache
		claudeCacheMu.Unlock()
		return snap
	}
	claudeCacheMu.Unlock()

	snap, err := fetchClaudeUsage()
	claudeCacheMu.Lock()
	defer claudeCacheMu.Unlock()
	if err != nil {
		if claudeCache.Available {
			out := claudeCache
			out.Message = err.Error()
			return out
		}
		return ProviderSnapshot{
			Available: false,
			Message:   err.Error(),
			FetchedAt: time.Now(),
		}
	}
	claudeCache = snap
	claudeCacheAt = time.Now()
	return snap
}

func fetchClaudeUsage() (ProviderSnapshot, error) {
	token, err := claudeAccessToken(false)
	if err != nil {
		return ProviderSnapshot{}, err
	}
	if token == "" {
		return ProviderSnapshot{}, fmt.Errorf("尚未登录 Claude Code，请先在终端执行 `claude` 登录")
	}

	for attempt := 0; attempt < 2; attempt++ {
		body, status, err := claudeUsageRequest(token)
		if err != nil {
			return ProviderSnapshot{}, fmt.Errorf("网络访问 Anthropic 失败: %w", err)
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			refreshed, rerr := claudeAccessToken(true)
			if rerr != nil || refreshed == "" || refreshed == token {
				return ProviderSnapshot{}, fmt.Errorf("凭证已过期，请重新登录 Claude Code")
			}
			token = refreshed
			continue
		}
		if status == http.StatusTooManyRequests {
			return ProviderSnapshot{}, fmt.Errorf("Anthropic /usage 端点限流，稍后自动重试")
		}
		if status < 200 || status >= 300 {
			return ProviderSnapshot{}, fmt.Errorf("Anthropic 返回 %d，稍后自动重试", status)
		}
		root, ok := body.(map[string]any)
		if !ok {
			return ProviderSnapshot{}, fmt.Errorf("Claude 额度响应解析失败")
		}
		primary, secondary := parseClaudeWindows(root)
		if primary == nil && secondary == nil {
			return ProviderSnapshot{}, fmt.Errorf("Claude 额度响应无窗口数据")
		}
		planType := stringField(root, "plan_type")
		if planType == "" && claudeCredsCache != nil {
			planType = claudeCredsCache.SubscriptionType
		}
		return ProviderSnapshot{
			Available: true,
			PlanType:  planType,
			Primary:   primary,
			Secondary: secondary,
			Source:    "anthropic_oauth_usage",
			FetchedAt: time.Now(),
		}, nil
	}
	return ProviderSnapshot{}, fmt.Errorf("Claude 凭证刷新失败，请重新登录")
}

func claudeUsageRequest(token string) (any, int, error) {
	req, err := http.NewRequest(http.MethodGet, claudeUsageURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", claudeBetaHeader)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", claudeUserAgent())

	resp, err := claudeHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, nil
	}
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func claudeAccessToken(forceRefresh bool) (string, error) {
	if !forceRefresh {
		if env := strings.TrimSpace(os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")); env != "" {
			return env, nil
		}
		if claudeTokenCache != "" && time.Now().Before(claudeTokenExpiry.Add(-time.Minute)) {
			return claudeTokenCache, nil
		}
	}
	creds, err := ReadClaudeCreds()
	if err != nil {
		return "", fmt.Errorf("读取 Claude Keychain 凭证失败")
	}
	if creds == nil {
		if runtime.GOOS != "darwin" {
			return "", fmt.Errorf("非 macOS 请设置 CLAUDE_CODE_OAUTH_TOKEN 环境变量")
		}
		return "", nil
	}
	claudeCredsCache = creds
	if !forceRefresh && creds.AccessToken != "" && creds.ExpiresAt > time.Now().Add(time.Minute).UnixMilli() {
		claudeTokenCache = creds.AccessToken
		claudeTokenExpiry = time.UnixMilli(creds.ExpiresAt)
		return creds.AccessToken, nil
	}
	if creds.RefreshToken == "" {
		if creds.AccessToken != "" {
			return creds.AccessToken, nil
		}
		return "", nil
	}
	refreshed, err := refreshClaudeToken(creds.RefreshToken)
	if err != nil || refreshed == nil {
		if creds.AccessToken != "" {
			return creds.AccessToken, nil
		}
		return "", err
	}
	claudeTokenCache = refreshed.AccessToken
	claudeTokenExpiry = time.UnixMilli(refreshed.ExpiresAt)
	next := *creds
	next.AccessToken = refreshed.AccessToken
	if refreshed.RefreshToken != "" {
		next.RefreshToken = refreshed.RefreshToken
	}
	next.ExpiresAt = refreshed.ExpiresAt
	_ = WriteClaudeCreds(next)
	claudeCredsCache = &next
	return refreshed.AccessToken, nil
}

type claudeRefreshResult struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    int64
}

func refreshClaudeToken(refreshTok string) (*claudeRefreshResult, error) {
	payload, _ := json.Marshal(map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": refreshTok,
		"client_id":     claudeOAuthClient,
	})
	req, err := http.NewRequest(http.MethodPost, claudeRefreshURL, strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", claudeUserAgent())

	resp, err := claudeHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("refresh http %d", resp.StatusCode)
	}
	var obj map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&obj); err != nil {
		return nil, err
	}
	access, _ := obj["access_token"].(string)
	if access == "" {
		return nil, fmt.Errorf("refresh missing access_token")
	}
	out := &claudeRefreshResult{AccessToken: access}
	if rt, ok := obj["refresh_token"].(string); ok && rt != "" {
		out.RefreshToken = rt
	}
	expiresIn := 8 * 3600
	if v, ok := obj["expires_in"].(float64); ok {
		expiresIn = int(v)
	}
	out.ExpiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second).UnixMilli()
	return out, nil
}

func claudeUserAgent() string {
	if ua := strings.TrimSpace(os.Getenv("AICP_CLAUDE_USER_AGENT")); ua != "" {
		return ua
	}
	return "claude-code/2.1.129"
}
