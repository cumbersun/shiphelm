package logic

import (
	"context"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginSSOLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLoginSSOLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginSSOLogic {
	return &LoginSSOLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

type LoginSSOResult struct {
	Token        string
	SetCookie    *http.Cookie
	HTTPStatus   int
	ErrorMessage string
}

func (l *LoginSSOLogic) LoginSSO(r *http.Request) *LoginSSOResult {
	out := &LoginSSOResult{HTTPStatus: http.StatusOK}
	if l.svcCtx == nil {
		out.HTTPStatus = http.StatusServiceUnavailable
		out.ErrorMessage = "auth not configured"
		return out
	}
	fullCfg := l.svcCtx.Conf()
	if !fullCfg.SSOEnabled() {
		out.HTTPStatus = http.StatusForbidden
		out.ErrorMessage = "sso login is disabled"
		return out
	}
	if l.svcCtx.AuthCenter == nil {
		out.HTTPStatus = http.StatusServiceUnavailable
		out.ErrorMessage = "auth not configured"
		return out
	}
	cfg := fullCfg.Auth
	ssoCfg := cfg.SSO
	usernameHdr := strings.TrimSpace(ssoCfg.UsernameHeader)
	if usernameHdr == "" {
		usernameHdr = "Auth-Username"
	}
	tokenHdr := strings.TrimSpace(ssoCfg.TokenHeader)
	if tokenHdr == "" {
		tokenHdr = "Auth-Token"
	}
	u1 := strings.TrimSpace(r.Header.Get(usernameHdr))
	t1 := strings.TrimSpace(r.Header.Get(tokenHdr))
	dbgUserHdr := strings.TrimSpace(ssoCfg.DebugUsernameHeader)
	if dbgUserHdr == "" {
		dbgUserHdr = "Debug-Auth-Username"
	}
	dbgTokHdr := strings.TrimSpace(ssoCfg.DebugTokenHeader)
	if dbgTokHdr == "" {
		dbgTokHdr = "Debug-Auth-Token"
	}
	du := strings.TrimSpace(r.Header.Get(dbgUserHdr))
	dt := strings.TrimSpace(r.Header.Get(dbgTokHdr))
	// 仅当配置 Debug 且同时传了 Debug 双头时走 Debug 凭证；否则一律用网关头并做远程验 Token。
	invokedViaDebugHeaders := false
	var ssoUser, ssoTok string
	if ssoCfg.Debug && du != "" && dt != "" {
		ssoUser = du
		ssoTok = dt
		invokedViaDebugHeaders = true
	} else {
		ssoUser = u1
		ssoTok = t1
	}
	ssoUser = repo.NormalizeSSOUsername(ssoUser)
	if ssoUser == "" || ssoTok == "" {
		out.HTTPStatus = http.StatusBadRequest
		out.ErrorMessage = "missing sso credentials"
		return out
	}
	if l.svcCtx.SSOVerifier == nil {
		out.HTTPStatus = http.StatusInternalServerError
		out.ErrorMessage = "sso verifier not configured"
		return out
	}
	data, err := l.svcCtx.SSOVerifier.VerifySSOToken(ssoUser, ssoTok, invokedViaDebugHeaders)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("sso verify: %v", err)
		out.HTTPStatus = http.StatusUnauthorized
		out.ErrorMessage = "sso verification failed"
		return out
	}
	dept := strings.TrimSpace(data.Department)
	if len([]rune(dept)) > 200 {
		dept = string([]rune(dept)[:200])
	}
	token, err := l.svcCtx.AuthCenter.Login(l.ctx, ssoUser, dept)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("auth login: %v", err)
		msg := err.Error()
		if strings.Contains(msg, "停用") {
			out.HTTPStatus = http.StatusForbidden
		} else {
			out.HTTPStatus = http.StatusUnauthorized
		}
		out.ErrorMessage = msg
		return out
	}
	if uk := repo.UserKeyFromSSOUsername(ssoUser); uk != "" {
		p := newUserProfileProvider(l.svcCtx)
		if err := p.ScheduleSyncFromLarkWithResolvedRoles(l.ctx, uk); err != nil {
			logx.WithContext(l.ctx).Errorf("[auth/sso] schedule profile sync: %v", err)
		}
		if err := ScheduleUserAvatarSync(l.ctx, l.svcCtx, uk); err != nil {
			logx.WithContext(l.ctx).Errorf("[auth/sso] schedule avatar sync: %v", err)
		}
	}
	out.Token = token
	cname := strings.TrimSpace(cfg.CookieName)
	if cname == "" {
		cname = "aicp_token"
	}
	maxAge := cfg.EffectiveSessionTTLSeconds()
	same := parseSameSite(cfg.CookieSameSite)
	out.SetCookie = &http.Cookie{
		Name:     cname,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  time.Now().Add(time.Duration(maxAge) * time.Second),
		HttpOnly: true,
		Secure:   cfg.CookieSecure,
		SameSite: same,
	}
	if d := strings.TrimSpace(cfg.CookieDomain); d != "" {
		out.SetCookie.Domain = d
	}
	return out
}

func parseSameSite(s string) http.SameSite {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "strict":
		return http.SameSiteStrictMode
	case "none":
		return http.SameSiteNoneMode
	default:
		return http.SameSiteLaxMode
	}
}
