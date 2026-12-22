package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis/redistest"
)

type fakeAuthUserStore struct {
	users map[string]*AuthUser
}

func (f *fakeAuthUserStore) FindBySSOUsername(_ context.Context, ssoUsername string) (*AuthUser, error) {
	if u, ok := f.users[ssoUsername]; ok {
		return u, nil
	}
	return nil, ErrUserNotFound
}

func (f *fakeAuthUserStore) Create(_ context.Context, ssoUsername string) (*AuthUser, error) {
	// 委托登录绝不能走到这里；走到就让测试炸出来。
	panic("LoginDelegated must never create users: " + ssoUsername)
}

func (f *fakeAuthUserStore) FindOne(_ context.Context, userID string) (*AuthUser, error) {
	for _, u := range f.users {
		if u.ID == userID {
			return u, nil
		}
	}
	return nil, ErrUserNotFound
}

func (f *fakeAuthUserStore) TouchLastAuthAt(context.Context, string) error { return nil }

func newTestCenter(t *testing.T, store AuthUserStore) *authCenter {
	t.Helper()
	rds := redistest.CreateRedis(t)
	center := NewAuthCenter(rds, "aicp-test", CoreConfig{
		MaxSessionCntPerUser: 10,
		JWT:                  JWTConfig{HmacSecret: "test-secret", Issuer: "aicp-test"},
		TTLSeconds:           int((24 * time.Hour).Seconds()),
	}, store)
	return center.(*authCenter)
}

func TestLoginDelegatedIssuesVerifiableShortSession(t *testing.T) {
	store := &fakeAuthUserStore{users: map[string]*AuthUser{"jory-ai": {ID: "user-jory", SSOUsername: "jory-ai", Status: "ACTIVE"}}}
	center := newTestCenter(t, store)
	ctx := context.Background()

	token, err := center.LoginDelegated(ctx, "jory-ai", "lark", 15*time.Minute)
	if err != nil {
		t.Fatalf("LoginDelegated() error = %v", err)
	}
	ssoName, sessionID, userID, err := center.VerifyToken(ctx, token)
	if err != nil || ssoName != "jory-ai" || userID != "user-jory" || sessionID == "" {
		t.Fatalf("VerifyToken() = %q %q %q %v", ssoName, sessionID, userID, err)
	}
	// 会话 key 的过期时间必须是委托 TTL，不是 24 小时。
	ttl, err := center.rds.TtlCtx(ctx, center.getSessionKey("jory-ai", sessionID))
	if err != nil || ttl <= 0 || ttl > int((15*time.Minute).Seconds()) {
		t.Fatalf("delegated session key ttl = %d (%v), want (0, 900]", ttl, err)
	}
	// 委托会话不续期。
	if _, refreshed, err := center.RefreshSession(ctx, "jory-ai", sessionID); err != nil || refreshed {
		t.Fatalf("RefreshSession() refreshed=%v err=%v, want no refresh for delegated session", refreshed, err)
	}
}

func TestLoginDelegatedNeverShortensExistingSessionsHashTTL(t *testing.T) {
	store := &fakeAuthUserStore{users: map[string]*AuthUser{"jory-ai": {ID: "user-jory", SSOUsername: "jory-ai", Status: "ACTIVE"}}}
	center := newTestCenter(t, store)
	ctx := context.Background()

	// 先有一条正常 24 小时的浏览器登录。
	browserToken, err := center.Login(ctx, "jory-ai", "")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	before, _ := center.rds.TtlCtx(ctx, center.getUserSessionsKey("jory-ai"))

	if _, err := center.LoginDelegated(ctx, "jory-ai", "lark", 15*time.Minute); err != nil {
		t.Fatalf("LoginDelegated() error = %v", err)
	}
	after, _ := center.rds.TtlCtx(ctx, center.getUserSessionsKey("jory-ai"))
	if after < before-5 {
		t.Fatalf("sessions hash ttl shortened by delegated login: before=%d after=%d", before, after)
	}
	// 浏览器会话仍然有效。
	if _, _, _, err := center.VerifyToken(ctx, browserToken); err != nil {
		t.Fatalf("browser session broken by delegated login: %v", err)
	}
}

func TestLoginDelegatedRefusesUnknownDisabledAndSourceless(t *testing.T) {
	store := &fakeAuthUserStore{users: map[string]*AuthUser{
		"active":   {ID: "u1", SSOUsername: "active", Status: "ACTIVE"},
		"disabled": {ID: "u2", SSOUsername: "disabled", Status: "DISABLED"},
	}}
	center := newTestCenter(t, store)
	ctx := context.Background()

	if _, err := center.LoginDelegated(ctx, "nobody", "lark", 0); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown user: err = %v, want ErrUserNotFound (and no auto-create)", err)
	}
	if _, err := center.LoginDelegated(ctx, "disabled", "lark", 0); err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("disabled user: err = %v, want 停用", err)
	}
	if _, err := center.LoginDelegated(ctx, "active", "  ", 0); err == nil {
		t.Fatal("empty source must be rejected")
	}
	// ttl<=0 走默认 15 分钟，且不得超过正常 TTL。
	token, err := center.LoginDelegated(ctx, "active", "lark", 0)
	if err != nil {
		t.Fatalf("default ttl: %v", err)
	}
	_, sessionID, _, err := center.VerifyToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	ttl, _ := center.rds.TtlCtx(ctx, center.getSessionKey("active", sessionID))
	if ttl <= 0 || ttl > int(DefaultDelegatedSessionTTL.Seconds()) {
		t.Fatalf("default delegated ttl = %d", ttl)
	}
}
