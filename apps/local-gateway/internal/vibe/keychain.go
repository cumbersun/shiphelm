package vibe

import (
	"encoding/json"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

// macOS Keychain access for Claude Code OAuth credentials.
// service = "Claude Code-credentials"; value is JSON: { claudeAiOauth: {accessToken, refreshToken, expiresAt, subscriptionType, ...}, organizationUuid }.
// `security find-generic-password -s X -w` can exit 1 with multiple accounts, so we
// first resolve the account via `-g` (attrs go to stderr), then read with `-a`.
const keychainService = "Claude Code-credentials"

type claudeCreds struct {
	AccessToken      string `json:"accessToken"`
	RefreshToken     string `json:"refreshToken"`
	ExpiresAt        int64  `json:"expiresAt"`
	SubscriptionType string `json:"subscriptionType"`
	Account          string `json:"-"`
}

var acctRe = regexp.MustCompile(`"acct"<blob>="([^"]+)"`)

func findKeychainAccount() string {
	cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", keychainService, "-g")
	out, _ := cmd.CombinedOutput() // attrs printed to stderr; CombinedOutput captures both
	m := acctRe.FindSubmatch(out)
	if m == nil {
		return ""
	}
	return string(m[1])
}

func readClaudeCreds() *claudeCreds {
	if runtime.GOOS != "darwin" {
		return nil
	}
	account := findKeychainAccount()
	args := []string{"find-generic-password", "-s", keychainService, "-w"}
	if account != "" {
		args = []string{"find-generic-password", "-s", keychainService, "-a", account, "-w"}
	}
	out, err := exec.Command("/usr/bin/security", args...).Output()
	if err != nil {
		return nil
	}
	raw := strings.TrimSpace(string(out))
	if raw == "" {
		return nil
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return nil
	}
	oauth, _ := parsed["claudeAiOauth"].(map[string]any)
	if oauth == nil {
		oauth = parsed
	}
	access, _ := oauth["accessToken"].(string)
	if access == "" {
		return nil
	}
	c := &claudeCreds{AccessToken: access, Account: account}
	if s, ok := oauth["refreshToken"].(string); ok {
		c.RefreshToken = s
	}
	if f, ok := oauth["expiresAt"].(float64); ok {
		c.ExpiresAt = int64(f)
	}
	if s, ok := oauth["subscriptionType"].(string); ok {
		c.SubscriptionType = s
	}
	return c
}

// writeClaudeCreds persists rotated tokens back to the Keychain (best-effort).
func writeClaudeCreds(c *claudeCreds, organizationUUID any) {
	if runtime.GOOS != "darwin" || c.Account == "" {
		return
	}
	value, _ := json.Marshal(map[string]any{
		"claudeAiOauth": map[string]any{
			"accessToken":      c.AccessToken,
			"refreshToken":     c.RefreshToken,
			"expiresAt":        c.ExpiresAt,
			"subscriptionType": c.SubscriptionType,
		},
		"organizationUuid": organizationUUID,
	})
	_ = exec.Command("/usr/bin/security", "add-generic-password", "-U",
		"-s", keychainService, "-a", c.Account, "-w", string(value)).Run()
}
