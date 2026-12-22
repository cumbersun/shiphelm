package usage

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultChatGPTBaseURL = "https://chatgpt.com/backend-api"
	codexRefreshTokenURL  = "https://auth.openai.com/oauth/token"
	codexOAuthClientID    = "app_EMoamEEZ73f0CkXaXp7hrann"
)

var (
	codexCache      ProviderSnapshot
	codexCacheAt    time.Time
	codexCacheMu    sync.Mutex
	codexCacheTTL   = 5 * time.Minute
	codexHTTPClient = &http.Client{Timeout: 15 * time.Second}
)

type codexAuthSnapshot struct {
	accessToken  string
	refreshToken string
	raw          map[string]any
	authPath     string
}

type codexRefreshResult struct {
	idToken      string
	accessToken  string
	refreshToken string
}

func probeCodex() ProviderSnapshot {
	codexCacheMu.Lock()
	if codexCache.Available && time.Since(codexCacheAt) < codexCacheTTL {
		snap := codexCache
		codexCacheMu.Unlock()
		return snap
	}
	codexCacheMu.Unlock()

	snap, err := fetchCodexUsage()
	codexCacheMu.Lock()
	defer codexCacheMu.Unlock()
	if err != nil {
		if codexCache.Available {
			out := codexCache
			out.Message = err.Error()
			return out
		}
		return ProviderSnapshot{
			Available: false,
			Message:   err.Error(),
			FetchedAt: time.Now(),
		}
	}
	codexCache = snap
	codexCacheAt = time.Now()
	return snap
}

func fetchCodexUsage() (ProviderSnapshot, error) {
	auth, err := readCodexAuth()
	if err != nil {
		return ProviderSnapshot{}, err
	}
	if auth.accessToken == "" {
		if auth.raw == nil {
			return ProviderSnapshot{}, fmt.Errorf("未找到 ~/.codex/auth.json，请先运行 codex login")
		}
		return ProviderSnapshot{}, fmt.Errorf("Codex 未登录，请先运行 codex login")
	}

	status, root, err := codexUsageRequest(auth.accessToken)
	if err != nil {
		return ProviderSnapshot{}, fmt.Errorf("Codex 额度请求失败: %w", err)
	}
	if status == http.StatusUnauthorized && auth.refreshToken != "" && auth.raw != nil {
		fresh, rerr := refreshCodexToken(auth.refreshToken)
		if rerr != nil || fresh == nil || fresh.accessToken == "" {
			return ProviderSnapshot{}, fmt.Errorf("Codex 登录已过期，请运行 codex login")
		}
		persistCodexTokens(auth, fresh)
		status, root, err = codexUsageRequest(fresh.accessToken)
		if err != nil {
			return ProviderSnapshot{}, fmt.Errorf("Codex 额度请求失败: %w", err)
		}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return ProviderSnapshot{}, fmt.Errorf("Codex 登录已过期，请运行 codex login")
	}
	if status == http.StatusTooManyRequests {
		return ProviderSnapshot{}, fmt.Errorf("Codex 额度接口限流，稍后自动重试")
	}
	if status < 200 || status >= 300 {
		return ProviderSnapshot{}, fmt.Errorf("Codex 额度接口返回 %d", status)
	}
	if root == nil {
		return ProviderSnapshot{}, fmt.Errorf("Codex 额度响应解析失败")
	}
	primary, secondary := parseCodexWindows(root)
	if primary == nil && secondary == nil {
		return ProviderSnapshot{}, fmt.Errorf("Codex 额度响应无 rate_limit 数据")
	}
	return ProviderSnapshot{
		Available: true,
		PlanType:  stringField(root, "plan_type"),
		Primary:   primary,
		Secondary: secondary,
		Source:    "wham_api",
		FetchedAt: time.Now(),
	}, nil
}

func codexUsageRequest(token string) (int, map[string]any, error) {
	baseURL := resolveCodexBaseURL()
	url := strings.TrimSuffix(baseURL, "/") + "/wham/usage"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", codexUserAgent())

	resp, err := codexHTTPClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, nil, nil
	}
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, root, nil
}

func refreshCodexToken(refreshToken string) (*codexRefreshResult, error) {
	payload, _ := json.Marshal(map[string]string{
		"client_id":     codexOAuthClientID,
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
	})
	req, err := http.NewRequest(http.MethodPost, codexRefreshTokenURL, strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", codexUserAgent())

	resp, err := codexHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("refresh http %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := &codexRefreshResult{}
	if v, ok := body["id_token"].(string); ok {
		out.idToken = v
	}
	if v, ok := body["access_token"].(string); ok {
		out.accessToken = v
	}
	if v, ok := body["refresh_token"].(string); ok {
		out.refreshToken = v
	}
	if out.accessToken == "" {
		return nil, fmt.Errorf("refresh missing access_token")
	}
	return out, nil
}

func persistCodexTokens(auth codexAuthSnapshot, fresh *codexRefreshResult) {
	if auth.authPath == "" || auth.raw == nil || fresh == nil {
		return
	}
	tokens, _ := auth.raw["tokens"].(map[string]any)
	if tokens == nil {
		tokens = map[string]any{}
	}
	if fresh.idToken != "" {
		tokens["id_token"] = fresh.idToken
	}
	if fresh.accessToken != "" {
		tokens["access_token"] = fresh.accessToken
	}
	if fresh.refreshToken != "" {
		tokens["refresh_token"] = fresh.refreshToken
	}
	auth.raw["tokens"] = tokens
	auth.raw["last_refresh"] = time.Now().UTC().Format(time.RFC3339Nano)
	data, err := json.MarshalIndent(auth.raw, "", "  ")
	if err != nil {
		return
	}
	tmp := auth.authPath + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, auth.authPath)
}

func readCodexAuth() (codexAuthSnapshot, error) {
	home := codexHome()
	if home == "" {
		return codexAuthSnapshot{}, fmt.Errorf("无法定位 Codex 配置目录")
	}
	path := filepath.Join(home, "auth.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return codexAuthSnapshot{authPath: path}, nil
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return codexAuthSnapshot{}, fmt.Errorf("Codex auth.json 解析失败")
	}
	snap := codexAuthSnapshot{raw: root, authPath: path}
	if key, ok := root["OPENAI_API_KEY"].(string); ok && strings.TrimSpace(key) != "" {
		snap.accessToken = strings.TrimSpace(key)
		return snap, nil
	}
	tokens, _ := root["tokens"].(map[string]any)
	if access, ok := tokens["access_token"].(string); ok && strings.TrimSpace(access) != "" {
		snap.accessToken = strings.TrimSpace(access)
	} else if idTok, ok := tokens["id_token"].(string); ok && strings.TrimSpace(idTok) != "" {
		snap.accessToken = strings.TrimSpace(idTok)
	}
	if refresh, ok := tokens["refresh_token"].(string); ok {
		snap.refreshToken = strings.TrimSpace(refresh)
	}
	return snap, nil
}

func codexHome() string {
	if raw := strings.TrimSpace(os.Getenv("CODEX_HOME")); raw != "" {
		return expandHome(raw)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

func resolveCodexBaseURL() string {
	configPath := filepath.Join(codexHome(), "config.toml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return defaultChatGPTBaseURL
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "chatgpt_base_url") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			continue
		}
		value := strings.TrimSpace(parts[1])
		value = strings.Trim(value, `"`)
		value = strings.TrimSuffix(value, "/")
		if (strings.HasPrefix(value, "https://chatgpt.com") ||
			strings.HasPrefix(value, "https://chat.openai.com")) &&
			!strings.Contains(value, "/backend-api") {
			value += "/backend-api"
		}
		if value != "" {
			return value
		}
	}
	return defaultChatGPTBaseURL
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func codexUserAgent() string {
	if ua := strings.TrimSpace(os.Getenv("AICP_CODEX_USER_AGENT")); ua != "" {
		return ua
	}
	return "codex-cli/0.1"
}
