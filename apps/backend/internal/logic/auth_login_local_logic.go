package logic

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	localLoginInvalidCredentialsMsg = "invalid username or password"
	localLoginRateLimitedMsg        = "too many failed login attempts, please try again later"
)

// LoginLocalLogic handles explicit opt-in local password authentication.
type LoginLocalLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLoginLocalLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLocalLogic {
	return &LoginLocalLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

type LoginLocalResult struct {
	HTTPStatus   int
	ErrorMessage string
	RetryAfter   time.Duration
	SetCookie    *http.Cookie
	Data         *types.AuthLoginLocalData
}

func isLocalAuthReady(svcCtx *svc.ServiceContext) bool {
	if svcCtx == nil {
		return false
	}
	cfg := svcCtx.Conf()
	return cfg.LocalAuthEnabled() &&
		svcCtx.AuthCenter != nil &&
		svcCtx.UserLocalCredentialRepo != nil
}

func (l *LoginLocalLogic) LoginLocal(username, password, clientIP string) *LoginLocalResult {
	if l.svcCtx == nil {
		return &LoginLocalResult{
			HTTPStatus:   http.StatusServiceUnavailable,
			ErrorMessage: "auth not configured",
		}
	}
	cfg := l.svcCtx.Conf()
	if !cfg.LocalAuthEnabled() {
		return &LoginLocalResult{
			HTTPStatus:   http.StatusForbidden,
			ErrorMessage: "local login is disabled",
		}
	}
	if l.svcCtx.AuthCenter == nil || l.svcCtx.UserLocalCredentialRepo == nil {
		return &LoginLocalResult{
			HTTPStatus:   http.StatusServiceUnavailable,
			ErrorMessage: "local login is unavailable",
		}
	}

	normUsername := aicpauth.NormalizeLocalUsername(username)
	if normUsername == "" || password == "" {
		return &LoginLocalResult{
			HTTPStatus:   http.StatusBadRequest,
			ErrorMessage: "username and password are required",
		}
	}

	maxAttempts := cfg.Auth.Local.EffectiveRateLimitMaxAttempts()
	window := cfg.Auth.Local.EffectiveRateLimitWindow()
	rlKey := aicpauth.LocalLoginRateLimitKey(clientIP, normUsername)

	if l.svcCtx.LocalLoginRateLimiter != nil {
		allowed, retryAfter, err := l.svcCtx.LocalLoginRateLimiter.Check(l.ctx, rlKey, maxAttempts)
		if err != nil {
			l.Errorf("[auth/local] rate limit check failed: %v", aicpauth.SanitizeError(err, password))
		} else if !allowed {
			return &LoginLocalResult{
				HTTPStatus:   http.StatusTooManyRequests,
				ErrorMessage: localLoginRateLimitedMsg,
				RetryAfter:   retryAfter,
			}
		}
	}

	cred, err := l.svcCtx.UserLocalCredentialRepo.FindByUsername(l.ctx, normUsername)
	if err != nil {
		if errors.Is(err, repo.ErrLocalCredentialNotFound) {
			// Equalize work factor with valid usernames to deter timing-based account enumeration.
			aicpauth.VerifyDummyPassword(password)
			l.recordFailure(rlKey, window, password)
			return &LoginLocalResult{
				HTTPStatus:   http.StatusUnauthorized,
				ErrorMessage: localLoginInvalidCredentialsMsg,
			}
		}
		l.Errorf("[auth/local] lookup credential failed: %v", aicpauth.SanitizeError(err, password))
		return &LoginLocalResult{
			HTTPStatus:   http.StatusInternalServerError,
			ErrorMessage: "authentication failed",
		}
	}

	if !aicpauth.VerifyPassword(cred.PasswordHash, password) {
		l.recordFailure(rlKey, window, password)
		return &LoginLocalResult{
			HTTPStatus:   http.StatusUnauthorized,
			ErrorMessage: localLoginInvalidCredentialsMsg,
		}
	}

	if !cred.Active {
		return &LoginLocalResult{
			HTTPStatus:   http.StatusForbidden,
			ErrorMessage: "account unavailable",
		}
	}

	if l.svcCtx.LocalLoginRateLimiter != nil {
		if err := l.svcCtx.LocalLoginRateLimiter.Reset(l.ctx, rlKey); err != nil {
			l.Errorf("[auth/local] reset rate limit failed: %v", aicpauth.SanitizeError(err, password, cred.PasswordHash))
		}
	}

	sessionToken, err := l.svcCtx.AuthCenter.Login(l.ctx, cred.UserKey, "")
	if err != nil {
		sanitized := aicpauth.SanitizeError(err, password, cred.PasswordHash, sessionToken)
		l.Errorf("[auth/local] issue session failed: user_id=%s err=%v", cred.UserID, sanitized)
		if strings.Contains(err.Error(), "停用") {
			return &LoginLocalResult{
				HTTPStatus:   http.StatusForbidden,
				ErrorMessage: "account unavailable",
			}
		}
		return &LoginLocalResult{
			HTTPStatus:   http.StatusInternalServerError,
			ErrorMessage: "failed to issue user session",
		}
	}

	l.Infof("[auth/local] login succeeded: user_id=%s", cred.UserID)

	return &LoginLocalResult{
		HTTPStatus: http.StatusOK,
		SetCookie:  buildAuthSessionCookie(cfg.Auth, sessionToken),
		Data: &types.AuthLoginLocalData{
			UserID:   cred.UserID,
			Username: cred.Username,
		},
	}
}

func (l *LoginLocalLogic) recordFailure(key string, window time.Duration, password string) {
	if l == nil || l.svcCtx == nil || l.svcCtx.LocalLoginRateLimiter == nil {
		return
	}
	if err := l.svcCtx.LocalLoginRateLimiter.RecordFailure(l.ctx, key, window); err != nil {
		l.Errorf("[auth/local] record failed attempt failed: %v", aicpauth.SanitizeError(err, password))
	}
}
