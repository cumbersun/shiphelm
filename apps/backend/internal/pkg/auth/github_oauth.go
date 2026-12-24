package auth

import (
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

const (
	defaultGitHubAuthorizeBaseURL = "https://github.com"
	defaultGitHubTokenBaseURL     = "https://github.com"
	defaultGitHubAPIBaseURL       = "https://api.github.com"
	defaultGitHubHTTPTimeout      = 10 * time.Second
	maxGitHubResponseBytes        = 1 << 20 // 1 MiB
)

// GitHubOAuthConfig holds endpoints and credentials for GitHub OAuth 2.0 Web flow.
type GitHubOAuthConfig struct {
	ClientID         string
	ClientSecret     string
	RedirectURL      string
	Scopes           []string
	AuthorizeBaseURL string
	TokenBaseURL     string
	APIBaseURL       string
	Timeout          time.Duration
}

// GitHubUser is the normalized user profile returned by GitHub's /user (and optional /user/emails) API.
type GitHubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
}

// GitHubOAuthClient performs GitHub OAuth authorize URL construction, code exchange, and user profile lookup.
type GitHubOAuthClient interface {
	AuthorizeURL(state string) (string, error)
	ExchangeCode(ctx context.Context, code string) (string, error)
	FetchUser(ctx context.Context, accessToken string) (*GitHubUser, error)
}

type githubOAuthClient struct {
	clientID         string
	clientSecret     string
	redirectURL      string
	scopes           []string
	authorizeBaseURL string
	tokenBaseURL     string
	apiBaseURL       string
	httpClient       *http.Client
}

var _ GitHubOAuthClient = (*githubOAuthClient)(nil)

// NewGitHubOAuthClient constructs a GitHub OAuth client without making any network calls.
func NewGitHubOAuthClient(cfg GitHubOAuthConfig) (GitHubOAuthClient, error) {
	clientID := strings.TrimSpace(cfg.ClientID)
	clientSecret := strings.TrimSpace(cfg.ClientSecret)
	redirectURL := strings.TrimSpace(cfg.RedirectURL)
	if clientID == "" || clientSecret == "" || redirectURL == "" {
		return nil, errors.New("github oauth client_id, client_secret, and redirect_url are required")
	}
	authorizeBase := strings.TrimRight(strings.TrimSpace(cfg.AuthorizeBaseURL), "/")
	if authorizeBase == "" {
		authorizeBase = defaultGitHubAuthorizeBaseURL
	}
	tokenBase := strings.TrimRight(strings.TrimSpace(cfg.TokenBaseURL), "/")
	if tokenBase == "" {
		tokenBase = defaultGitHubTokenBaseURL
	}
	apiBase := strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/")
	if apiBase == "" {
		apiBase = defaultGitHubAPIBaseURL
	}
	scopes := make([]string, 0, len(cfg.Scopes))
	for _, s := range cfg.Scopes {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			scopes = append(scopes, trimmed)
		}
	}
	if len(scopes) == 0 {
		scopes = []string{"read:user", "user:email"}
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultGitHubHTTPTimeout
	}
	return &githubOAuthClient{
		clientID:         clientID,
		clientSecret:     clientSecret,
		redirectURL:      redirectURL,
		scopes:           scopes,
		authorizeBaseURL: authorizeBase,
		tokenBaseURL:     tokenBase,
		apiBaseURL:       apiBase,
		httpClient:       &http.Client{Timeout: timeout},
	}, nil
}

func (c *githubOAuthClient) AuthorizeURL(state string) (string, error) {
	state = strings.TrimSpace(state)
	if state == "" {
		return "", errors.New("oauth state is required")
	}
	parsed, err := url.Parse(c.authorizeBaseURL + "/login/oauth/authorize")
	if err != nil {
		return "", fmt.Errorf("build github authorize url: %w", err)
	}
	q := parsed.Query()
	q.Set("client_id", c.clientID)
	q.Set("redirect_uri", c.redirectURL)
	q.Set("scope", strings.Join(c.scopes, " "))
	q.Set("state", state)
	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}

type githubTokenResponse struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	Scope            string `json:"scope"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (c *githubOAuthClient) ExchangeCode(ctx context.Context, code string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", errors.New("oauth code is required")
	}
	form := url.Values{}
	form.Set("client_id", c.clientID)
	form.Set("client_secret", c.clientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", c.redirectURL)

	endpoint := c.tokenBaseURL + "/login/oauth/access_token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", SanitizeError(fmt.Errorf("build github token request: %w", err), c.clientSecret, code)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "shiphelm")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", SanitizeError(fmt.Errorf("github token exchange request failed: %w", err), c.clientSecret, code)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitHubResponseBytes))
	if err != nil {
		return "", SanitizeError(fmt.Errorf("read github token response: %w", err), c.clientSecret, code)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github token exchange returned status %d", resp.StatusCode)
	}

	var tokenResp githubTokenResponse
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", errors.New("decode github token response failed")
	}
	if strings.TrimSpace(tokenResp.Error) != "" {
		desc := RedactSecrets(strings.TrimSpace(tokenResp.ErrorDescription), c.clientSecret, code, tokenResp.AccessToken)
		errCode := RedactSecrets(strings.TrimSpace(tokenResp.Error), c.clientSecret, code, tokenResp.AccessToken)
		if desc != "" {
			return "", fmt.Errorf("github token exchange rejected (%s): %s", errCode, desc)
		}
		return "", fmt.Errorf("github token exchange rejected (%s)", errCode)
	}
	accessToken := strings.TrimSpace(tokenResp.AccessToken)
	if accessToken == "" {
		return "", errors.New("github token response missing access_token")
	}
	return accessToken, nil
}

type githubEmailEntry struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

func (c *githubOAuthClient) FetchUser(ctx context.Context, accessToken string) (*GitHubUser, error) {
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return nil, errors.New("github access token is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBaseURL+"/user", nil)
	if err != nil {
		return nil, SanitizeError(fmt.Errorf("build github user request: %w", err), c.clientSecret, accessToken)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "shiphelm")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, SanitizeError(fmt.Errorf("github user request failed: %w", err), c.clientSecret, accessToken)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitHubResponseBytes))
	if err != nil {
		return nil, SanitizeError(fmt.Errorf("read github user response: %w", err), c.clientSecret, accessToken)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github user api returned status %d", resp.StatusCode)
	}

	var user GitHubUser
	if err := json.Unmarshal(body, &user); err != nil {
		return nil, errors.New("decode github user response failed")
	}
	user.Login = strings.TrimSpace(user.Login)
	user.Name = strings.TrimSpace(user.Name)
	user.Email = strings.TrimSpace(user.Email)
	user.AvatarURL = strings.TrimSpace(user.AvatarURL)
	if user.ID <= 0 || user.Login == "" {
		return nil, errors.New("github user response missing id or login")
	}

	if user.Email == "" {
		if email := c.fetchPrimaryEmailBestEffort(ctx, accessToken); email != "" {
			user.Email = email
		}
	}
	return &user, nil
}

func (c *githubOAuthClient) fetchPrimaryEmailBestEffort(ctx context.Context, accessToken string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBaseURL+"/user/emails", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "shiphelm")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitHubResponseBytes))
	if err != nil {
		return ""
	}
	var entries []githubEmailEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.Primary && entry.Verified && strings.TrimSpace(entry.Email) != "" {
			return strings.TrimSpace(entry.Email)
		}
	}
	for _, entry := range entries {
		if entry.Verified && strings.TrimSpace(entry.Email) != "" {
			return strings.TrimSpace(entry.Email)
		}
	}
	return ""
}
