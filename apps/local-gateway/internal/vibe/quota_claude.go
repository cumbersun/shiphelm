package vibe

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"time"
)

// Claude usage fetcher. Ported from Orbit apps/bridge/src/vibe/quota/claude.ts.
//   GET https://api.anthropic.com/api/oauth/usage
//   Authorization: Bearer <oauth access_token>; anthropic-beta: oauth-2025-04-20; User-Agent: claude-code/x.y.z
// Token: env CLAUDE_CODE_OAUTH_TOKEN > Keychain > refresh via console.anthropic.com/v1/oauth/token.
const (
	claudeUsageURL   = "https://api.anthropic.com/api/oauth/usage"
	claudeRefreshURL = "https://console.anthropic.com/v1/oauth/token"
	claudeClientID   = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	claudeBeta       = "oauth-2025-04-20"
)

func claudeUserAgent() string {
	if ua := os.Getenv("VIBE_CLAUDE_USER_AGENT"); ua != "" {
		return ua
	}
	return "claude-code/2.1.129"
}

func fetchClaudeUsage() QuotaSnapshot {
	now := nowMs()
	creds := readClaudeCreds()
	var planType *string
	mk := func(lastErr string, body map[string]any) QuotaSnapshot {
		q := QuotaSnapshot{Tool: ToolClaude, UpdatedAt: now}
		if body != nil {
			q.FiveHour = parseWindow(firstOf(body, "five_hour", "fiveHour"))
			q.SevenDay = parseWindow(firstOf(body, "seven_day", "sevenDay"))
			if p := strField(body, "plan_type"); p != nil {
				planType = p
			}
		}
		if planType == nil && creds != nil && creds.SubscriptionType != "" {
			planType = &creds.SubscriptionType
		}
		q.PlanType = planType
		if lastErr != "" {
			q.LastError = &lastErr
		}
		return q
	}

	token := os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")
	if token == "" && creds != nil {
		token = creds.AccessToken
	}
	if token == "" {
		return mk("auth required — run claude", nil)
	}

	client := &http.Client{Timeout: 8 * time.Second}
	for attempt := 0; attempt < 2; attempt++ {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, claudeUsageURL, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("anthropic-beta", claudeBeta)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", claudeUserAgent())
		res, err := client.Do(req)
		if err != nil {
			return mk("fetch_failed: "+err.Error(), nil)
		}
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 && creds != nil && creds.RefreshToken != "" {
			res.Body.Close()
			if refreshed := refreshClaudeToken(client, creds); refreshed != "" && refreshed != token {
				token = refreshed
				continue
			}
			return mk("unauthorized", nil)
		}
		if res.StatusCode == http.StatusTooManyRequests {
			res.Body.Close()
			return mk("rate limited", nil)
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return mk("http_"+res.Status, nil)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		var body map[string]any
		if json.Unmarshal(b, &body) != nil {
			return mk("parse_error", nil)
		}
		return mk("", body)
	}
	return mk("refresh_loop", nil)
}

func refreshClaudeToken(client *http.Client, creds *claudeCreds) string {
	payload, _ := json.Marshal(map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": creds.RefreshToken,
		"client_id":     claudeClientID,
	})
	req, _ := http.NewRequest(http.MethodPost, claudeRefreshURL, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", claudeUserAgent())
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ""
	}
	b, _ := io.ReadAll(res.Body)
	var obj map[string]any
	if json.Unmarshal(b, &obj) != nil {
		return ""
	}
	access, _ := obj["access_token"].(string)
	if access == "" {
		return ""
	}
	creds.AccessToken = access
	if r, ok := obj["refresh_token"].(string); ok && r != "" {
		creds.RefreshToken = r
	}
	if exp, ok := obj["expires_in"].(float64); ok {
		creds.ExpiresAt = nowMs() + int64(exp)*1000
	}
	writeClaudeCreds(creds, nil)
	return access
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	return nil
}
