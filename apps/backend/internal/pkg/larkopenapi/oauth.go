package larkopenapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OAuthConfig holds Feishu user OAuth settings used by quality-review writeback.
type OAuthConfig struct {
	RedirectURL string
	// Scopes is a space-separated list, e.g. "docx:document docx:document:readonly".
	Scopes string
}

func (c *Client) OAuthEnabled(oauth OAuthConfig) bool {
	return c.Ready() && strings.TrimSpace(oauth.RedirectURL) != ""
}

// BuildUserAuthorizeURL returns the Feishu OAuth authorization page URL.
func (c *Client) BuildUserAuthorizeURL(oauth OAuthConfig, state string) (string, error) {
	if !c.OAuthEnabled(oauth) {
		return "", fmt.Errorf("lark oauth is not configured")
	}
	state = strings.TrimSpace(state)
	if state == "" {
		return "", fmt.Errorf("oauth state is required")
	}
	scopes := strings.TrimSpace(oauth.Scopes)
	if scopes == "" {
		scopes = "docx:document docx:document:readonly offline_access"
	}
	values := url.Values{}
	values.Set("app_id", c.cfg.AppID)
	values.Set("redirect_uri", oauth.RedirectURL)
	values.Set("scope", scopes)
	values.Set("state", state)
	return strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/authen/v1/authorize?" + values.Encode(), nil
}

// UserToken is a Feishu user_access_token grant.
type UserToken struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	TokenType    string
	Scope        string
	OpenID       string
	UnionID      string
	ExpiresAt    time.Time
}

// ExchangeUserCode exchanges an authorization code for a user_access_token.
func (c *Client) ExchangeUserCode(ctx context.Context, oauth OAuthConfig, code string) (*UserToken, error) {
	if !c.OAuthEnabled(oauth) {
		return nil, fmt.Errorf("lark oauth is not configured")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("oauth code is required")
	}
	payload := map[string]string{
		"grant_type":   "authorization_code",
		"client_id":    c.cfg.AppID,
		"client_secret": c.cfg.AppSecret,
		"code":         code,
		"redirect_uri": oauth.RedirectURL,
	}
	return c.postOAuthToken(ctx, payload)
}

// RefreshUserToken refreshes an expired user_access_token.
func (c *Client) RefreshUserToken(ctx context.Context, refreshToken string) (*UserToken, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, fmt.Errorf("refresh token is required")
	}
	payload := map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     c.cfg.AppID,
		"client_secret": c.cfg.AppSecret,
		"refresh_token": refreshToken,
	}
	return c.postOAuthToken(ctx, payload)
}

func (c *Client) postOAuthToken(ctx context.Context, payload map[string]string) (*UserToken, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	reqURL := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/authen/v2/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark oauth token http: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var result struct {
		Code                  int    `json:"code"`
		Msg                   string `json:"msg"`
		AccessToken           string `json:"access_token"`
		RefreshToken          string `json:"refresh_token"`
		TokenType             string `json:"token_type"`
		ExpiresIn             int    `json:"expires_in"`
		RefreshTokenExpiresIn int    `json:"refresh_token_expires_in"`
		Scope                 string `json:"scope"`
		OpenID                string `json:"open_id"`
		UnionID               string `json:"union_id"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("lark oauth token decode: %w body=%s", err, string(respBody))
	}
	if result.Code != 0 || strings.TrimSpace(result.AccessToken) == "" {
		return nil, fmt.Errorf("lark oauth token code=%d msg=%s", result.Code, result.Msg)
	}
	expiresIn := result.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 7200
	}
	return &UserToken{
		AccessToken:  result.AccessToken,
		RefreshToken: result.RefreshToken,
		ExpiresIn:    expiresIn,
		TokenType:    result.TokenType,
		Scope:        result.Scope,
		OpenID:       result.OpenID,
		UnionID:      result.UnionID,
		ExpiresAt:    time.Now().UTC().Add(time.Duration(expiresIn) * time.Second),
	}, nil
}
