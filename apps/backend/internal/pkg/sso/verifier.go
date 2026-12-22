package sso

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

const defaultVerifyBaseURL = "https://sso.gatexsecurity.com/api/public/token?id="

// SSOTokenData mirrors hub gate SSO API payload subset.
type SSOTokenData struct {
	Username         string `json:"username"`
	Department       string `json:"department"`
	Valid            bool   `json:"valid"`
	ExpiredTimeMills int64  `json:"expiredTimeMills"`
}

type Verifier struct {
	debug         bool
	userWhiteList map[string]bool
	verifyBaseURL string
	httpClient    *http.Client
}

func NewVerifier(cfg config.AuthSSO) *Verifier {
	wl := make(map[string]bool, len(cfg.UserAllowList))
	for _, u := range cfg.UserAllowList {
		wl[strings.TrimSpace(u)] = true
	}
	base := strings.TrimSpace(cfg.VerifyBaseURL)
	if base == "" {
		base = defaultVerifyBaseURL
	}
	return &Verifier{
		debug:         cfg.Debug,
		userWhiteList: wl,
		verifyBaseURL: base,
		httpClient:    &http.Client{Timeout: 10 * time.Second},
	}
}

// VerifySSOToken 校验 SSO token。invokedViaDebugHeaders 为 true 表示请求同时带了 Debug 用户名/Token 头且 Auth.SSO.Debug 已开启：
// 此时白名单用户可走本地假数据；否则（未用 Debug 头）始终调远程接口验真。
func (v *Verifier) VerifySSOToken(username, token string, invokedViaDebugHeaders bool) (*SSOTokenData, error) {
	if invokedViaDebugHeaders && v.debug && v.userWhiteList[username] {
		return &SSOTokenData{
			Username:         username,
			Department:       "test",
			Valid:            true,
			ExpiredTimeMills: time.Now().Add(24 * time.Hour).UnixMilli(),
		}, nil
	}
	return v.verifyRemote(username, token)
}

func (v *Verifier) verifyRemote(username, token string) (*SSOTokenData, error) {
	url := v.verifyBaseURL + token
	resp, err := v.httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("sso api: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var result struct {
		Code    string        `json:"code"`
		Message string        `json:"message"`
		Data    *SSOTokenData `json:"data,omitempty"`
		Success bool          `json:"success"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("sso json: %w", err)
	}
	if !result.Success {
		return nil, fmt.Errorf("sso: %s", result.Message)
	}
	if result.Data == nil || !result.Data.Valid {
		return nil, errors.New("sso token invalid")
	}
	if result.Data.Username != username {
		return nil, errors.New("sso username mismatch")
	}
	if result.Data.ExpiredTimeMills < time.Now().UnixMilli() {
		return nil, errors.New("sso token expired")
	}
	return result.Data, nil
}
