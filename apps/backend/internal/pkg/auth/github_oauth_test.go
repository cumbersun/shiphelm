package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

func TestRedisOAuthStateStoreOneTimeConsumeAndExpiry(t *testing.T) {
	mr := miniredis.RunT(t)
	rds := redis.MustNewRedis(redis.RedisConf{Host: mr.Addr(), Type: "node"})
	store := NewRedisOAuthStateStore(rds, "shiphelm-test")
	ctx := context.Background()

	state, err := store.Issue(ctx, "github", "/workbench", 5*time.Minute)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if len(state) < 32 {
		t.Fatalf("expected high-entropy state token, got len=%d", len(state))
	}

	// Wrong provider cannot consume the state.
	if _, err := store.Consume(ctx, "gitlab", state); !errors.Is(err, ErrInvalidOAuthState) {
		t.Fatalf("expected ErrInvalidOAuthState for wrong provider, got %v", err)
	}

	// First valid consumption succeeds.
	got, err := store.Consume(ctx, "github", state)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if got.Provider != "github" || got.ReturnTo != "/workbench" {
		t.Fatalf("unexpected state payload: %+v", got)
	}

	// Replay consumption must fail.
	if _, err := store.Consume(ctx, "github", state); !errors.Is(err, ErrInvalidOAuthState) {
		t.Fatalf("expected ErrInvalidOAuthState on replay, got %v", err)
	}

	// Expired state must fail.
	expiring, err := store.Issue(ctx, "github", "/", 2*time.Second)
	if err != nil {
		t.Fatalf("Issue expiring: %v", err)
	}
	mr.FastForward(5 * time.Second)
	if _, err := store.Consume(ctx, "github", expiring); !errors.Is(err, ErrInvalidOAuthState) {
		t.Fatalf("expected ErrInvalidOAuthState for expired state, got %v", err)
	}
}

func TestGitHubOAuthClientFlowAndSecretRedaction(t *testing.T) {
	const (
		syntheticSecret = "synthetic-client-secret-never-log-123"
		syntheticCode   = "synthetic-oauth-code-456"
		syntheticToken  = "synthetic-access-token-never-log-789"
	)

	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			if r.Method != http.MethodPost {
				t.Errorf("expected POST for token exchange, got %s", r.Method)
			}
			// Secret must not be sent in query string.
			if r.URL.RawQuery != "" {
				t.Errorf("unexpected query params on token endpoint: %q", r.URL.RawQuery)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			if r.Form.Get("code") == "bad-echo-secret" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error":             "bad_verification_code",
					"error_description": "rejected secret=" + syntheticSecret + " code=bad-echo-secret",
				})
				return
			}
			if r.Form.Get("client_secret") != syntheticSecret || r.Form.Get("code") != syntheticCode {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"access_token": syntheticToken,
				"token_type":   "bearer",
				"scope":        "read:user,user:email",
			})
		case "/user":
			if r.Header.Get("Authorization") != "Bearer "+syntheticToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         1042,
				"login":      "octocat",
				"name":       "The Octocat",
				"email":      "",
				"avatar_url": "https://avatars.example.com/u/1042",
			})
		case "/user/emails":
			if r.Header.Get("Authorization") != "Bearer "+syntheticToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"email": "secondary@example.com", "primary": false, "verified": true},
				{"email": "octocat@example.com", "primary": true, "verified": true},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGH.Close()

	client, err := NewGitHubOAuthClient(GitHubOAuthConfig{
		ClientID:         "client-id-123",
		ClientSecret:     syntheticSecret,
		RedirectURL:      "https://shiphelm.example.com/api/auth/github/callback",
		AuthorizeBaseURL: mockGH.URL,
		TokenBaseURL:     mockGH.URL,
		APIBaseURL:       mockGH.URL,
	})
	if err != nil {
		t.Fatalf("NewGitHubOAuthClient: %v", err)
	}

	authURL, err := client.AuthorizeURL("state-xyz")
	if err != nil {
		t.Fatalf("AuthorizeURL: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authorize url: %v", err)
	}
	if parsed.Path != "/login/oauth/authorize" || parsed.Query().Get("state") != "state-xyz" || parsed.Query().Get("client_id") != "client-id-123" {
		t.Fatalf("unexpected authorize url: %s", authURL)
	}
	if strings.Contains(authURL, syntheticSecret) {
		t.Fatal("authorize URL leaked client_secret")
	}

	ctx := context.Background()
	tok, err := client.ExchangeCode(ctx, syntheticCode)
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if tok != syntheticToken {
		t.Fatalf("token mismatch: got %q", tok)
	}

	user, err := client.FetchUser(ctx, tok)
	if err != nil {
		t.Fatalf("FetchUser: %v", err)
	}
	if user.ID != 1042 || user.Login != "octocat" || user.Email != "octocat@example.com" {
		t.Fatalf("unexpected GitHub user: %+v", user)
	}

	// Verify echoed secrets in upstream error responses are scrubbed.
	_, err = client.ExchangeCode(ctx, "bad-echo-secret")
	if err == nil {
		t.Fatal("expected error for bad-echo-secret")
	}
	if strings.Contains(err.Error(), syntheticSecret) || strings.Contains(err.Error(), "bad-echo-secret") {
		t.Fatalf("error leaked secret or code: %v", err)
	}
}

func TestIsBuiltinWhitelistIncludesPublicGitHubAuthRoutes(t *testing.T) {
	for _, tc := range []struct {
		method string
		path   string
		want   bool
	}{
		{http.MethodGet, "/api/auth/providers", true},
		{http.MethodGet, "/api/auth/github/login", true},
		{http.MethodGet, "/api/auth/github/callback", true},
		{http.MethodPost, "/api/auth/login/sso", true},
		{http.MethodPost, "/api/auth/logout", false},
		{http.MethodPost, "/api/auth/logout-all", false},
		{http.MethodGet, "/api/user/me", false},
	} {
		if got := IsBuiltinWhitelist(tc.method, tc.path); got != tc.want {
			t.Errorf("IsBuiltinWhitelist(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}
