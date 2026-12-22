package usage

import (
	"encoding/json"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

const claudeKeychainService = "Claude Code-credentials"

var acctRE = regexp.MustCompile(`"acct"<blob>="([^"]+)"`)

// ClaudeCreds Claude Code OAuth 凭证（macOS Keychain）。
type ClaudeCreds struct {
	AccessToken      string
	RefreshToken     string
	ExpiresAt        int64
	SubscriptionType string
	RateLimitTier    string
	OrganizationUUID string
	Account          string
}

type securityResult struct {
	stdout string
	stderr string
	code   int
}

func runSecurity(args ...string) securityResult {
	cmd := exec.Command("/usr/bin/security", args...)
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return securityResult{stdout: string(out), stderr: string(exit.Stderr), code: exit.ExitCode()}
		}
		return securityResult{stderr: "spawn_failed", code: -1}
	}
	return securityResult{stdout: string(out), code: 0}
}

func findClaudeKeychainAccount() string {
	res := runSecurity("find-generic-password", "-s", claudeKeychainService, "-g")
	if res.code != 0 {
		return ""
	}
	m := acctRE.FindStringSubmatch(res.stderr + res.stdout)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// ReadClaudeCreds 读取 macOS Keychain 中的 Claude Code OAuth 凭证。
func ReadClaudeCreds() (*ClaudeCreds, error) {
	if runtime.GOOS != "darwin" {
		return nil, nil
	}
	account := findClaudeKeychainAccount()
	if account == "" {
		return nil, nil
	}
	res := runSecurity(
		"find-generic-password",
		"-s", claudeKeychainService,
		"-a", account,
		"-w",
	)
	if res.code != 0 {
		return nil, nil
	}
	raw := strings.TrimSpace(res.stdout)
	if raw == "" {
		return nil, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, err
	}
	oauth := asMap(parsed["claudeAiOauth"])
	if oauth == nil {
		oauth = parsed
	}
	access, _ := oauth["accessToken"].(string)
	if access == "" {
		return nil, nil
	}
	creds := &ClaudeCreds{
		AccessToken: access,
		Account:     account,
	}
	if rt, ok := oauth["refreshToken"].(string); ok {
		creds.RefreshToken = rt
	}
	if exp, ok := oauth["expiresAt"].(float64); ok {
		creds.ExpiresAt = int64(exp)
	}
	if st, ok := oauth["subscriptionType"].(string); ok {
		creds.SubscriptionType = st
	}
	if rt, ok := oauth["rateLimitTier"].(string); ok {
		creds.RateLimitTier = rt
	}
	if ou, ok := parsed["organizationUuid"].(string); ok {
		creds.OrganizationUUID = ou
	}
	return creds, nil
}

// WriteClaudeCreds 写回轮换后的 OAuth 凭证；失败不致命。
func WriteClaudeCreds(next ClaudeCreds) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	account := next.Account
	if account == "" {
		account = findClaudeKeychainAccount()
	}
	if account == "" {
		return false
	}
	value, err := json.Marshal(map[string]any{
		"claudeAiOauth": map[string]any{
			"accessToken":      next.AccessToken,
			"refreshToken":     next.RefreshToken,
			"expiresAt":        next.ExpiresAt,
			"subscriptionType": next.SubscriptionType,
			"rateLimitTier":    next.RateLimitTier,
		},
		"organizationUuid": next.OrganizationUUID,
	})
	if err != nil {
		return false
	}
	res := runSecurity(
		"add-generic-password",
		"-U",
		"-s", claudeKeychainService,
		"-a", account,
		"-w", string(value),
	)
	return res.code == 0
}
