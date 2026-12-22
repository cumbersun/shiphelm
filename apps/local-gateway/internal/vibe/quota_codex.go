package vibe

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Codex (ChatGPT) usage fetcher. Ported from Orbit apps/bridge/src/vibe/quota/codex.ts.
//   GET https://chatgpt.com/backend-api/wham/usage  (Bearer from ~/.codex/auth.json tokens.access_token)
//   refresh via https://auth.openai.com/oauth/token (client_id app_EMoamEEZ73f0CkXaXp7hrann).
const (
	codexUsageURL   = "https://chatgpt.com/backend-api/wham/usage"
	codexRefreshURL = "https://auth.openai.com/oauth/token"
	codexClientID   = "app_EMoamEEZ73f0CkXaXp7hrann"
	oneDaySeconds   = 24 * 60 * 60
)

func codexAuthFile() string {
	return filepath.Join(homeDirOr(), ".codex", "auth.json")
}

func fetchCodexUsage() QuotaSnapshot {
	now := nowMs()
	mk := func(lastErr string, body map[string]any) QuotaSnapshot {
		q := QuotaSnapshot{Tool: ToolCodex, UpdatedAt: now}
		if body != nil {
			rl, _ := body["rate_limit"].(map[string]any)
			w1 := parseWindow(firstOf(rl, "primary_window", "primary"))
			w2 := parseWindow(firstOf(rl, "secondary_window", "secondary"))
			q.FiveHour, q.SevenDay = slotCodexWindows(w1, w2)
			q.PlanType = strField(body, "plan_type")
		}
		if lastErr != "" {
			q.LastError = &lastErr
		}
		return q
	}

	raw, err := os.ReadFile(codexAuthFile())
	if err != nil {
		return mk("auth file missing — run codex login", nil)
	}
	var auth map[string]any
	if json.Unmarshal(raw, &auth) != nil {
		return mk("auth parse error", nil)
	}
	access, refresh := codexTokens(auth)
	if access == "" {
		return mk("auth required — run codex login", nil)
	}

	client := &http.Client{Timeout: 8 * time.Second}
	res, err := codexGetUsage(client, access)
	if err != nil {
		return mk("fetch_failed: "+err.Error(), nil)
	}
	if res.StatusCode == http.StatusUnauthorized && refresh != "" {
		res.Body.Close()
		if newAccess := refreshCodexToken(client, auth, refresh); newAccess != "" {
			res, err = codexGetUsage(client, newAccess)
			if err != nil {
				return mk("fetch_failed: "+err.Error(), nil)
			}
		} else {
			return mk("auth expired — run codex login", nil)
		}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return mk("auth expired — run codex login", nil)
	}
	if res.StatusCode == http.StatusTooManyRequests {
		return mk("rate limited", nil)
	}
	if res.StatusCode != http.StatusOK {
		return mk("http_"+res.Status, nil)
	}
	var body map[string]any
	if json.NewDecoder(res.Body).Decode(&body) != nil {
		return mk("parse_error", nil)
	}
	return mk("", body)
}

func codexTokens(auth map[string]any) (access, refresh string) {
	if k, ok := auth["OPENAI_API_KEY"].(string); ok && k != "" {
		return k, ""
	}
	t, _ := auth["tokens"].(map[string]any)
	if t == nil {
		return "", ""
	}
	if s, ok := t["access_token"].(string); ok && s != "" {
		access = s
	} else if s, ok := t["id_token"].(string); ok {
		access = s
	}
	if s, ok := t["refresh_token"].(string); ok {
		refresh = s
	}
	return access, refresh
}

func codexGetUsage(client *http.Client, token string) (*http.Response, error) {
	req, _ := http.NewRequest(http.MethodGet, codexUsageURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "codex-cli/0.1")
	return client.Do(req)
}

func refreshCodexToken(client *http.Client, auth map[string]any, refresh string) string {
	payload, _ := json.Marshal(map[string]any{
		"client_id":     codexClientID,
		"grant_type":    "refresh_token",
		"refresh_token": refresh,
	})
	req, _ := http.NewRequest(http.MethodPost, codexRefreshURL, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		if res != nil {
			res.Body.Close()
		}
		return ""
	}
	defer res.Body.Close()
	var obj map[string]any
	if json.NewDecoder(res.Body).Decode(&obj) != nil {
		return ""
	}
	access, _ := obj["access_token"].(string)
	if access == "" {
		return ""
	}
	// persist rotated tokens back to auth.json (best-effort, atomic).
	t, _ := auth["tokens"].(map[string]any)
	if t == nil {
		t = map[string]any{}
	}
	t["access_token"] = access
	if r, ok := obj["refresh_token"].(string); ok && r != "" {
		t["refresh_token"] = r
	}
	if id, ok := obj["id_token"].(string); ok && id != "" {
		t["id_token"] = id
	}
	auth["tokens"] = t
	auth["last_refresh"] = time.Unix(nowMs()/1000, 0).UTC().Format(time.RFC3339)
	if out, e := json.MarshalIndent(auth, "", "  "); e == nil {
		tmp := codexAuthFile() + ".tmp"
		if os.WriteFile(tmp, out, 0o600) == nil {
			_ = os.Rename(tmp, codexAuthFile())
		}
	}
	return access
}

// slotCodexWindows assigns windows to 5h/7d by duration (Free has only a 7d primary;
// Plus has 5h primary + 7d secondary). Avoids mislabeling Free's window as "5h".
func slotCodexWindows(w1, w2 *QuotaWindow) (fiveHour, sevenDay *QuotaWindow) {
	isShort := func(w *QuotaWindow) bool {
		return w != nil && (w.WindowSeconds == nil || *w.WindowSeconds < oneDaySeconds)
	}
	for _, w := range []*QuotaWindow{w1, w2} {
		if w == nil {
			continue
		}
		if isShort(w) && fiveHour == nil {
			fiveHour = w
		} else if sevenDay == nil {
			sevenDay = w
		} else if fiveHour == nil {
			fiveHour = w
		}
	}
	return fiveHour, sevenDay
}

func homeDirOr() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}
