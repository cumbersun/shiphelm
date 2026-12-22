package console

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"net/http"
)

type HarnessPrincipal struct {
	Username string `json:"user_key"`
	UserID   string `json:"userId"`
	Role     string `json:"harness_role"`
	User     User   `json:"user"`
}

// HarnessRole maps the existing module grant; it does not assign membership.
func HarnessRole(member *Member) string {
	if member == nil {
		return "viewer"
	}
	if !member.AccountAvailable || member.Status != "active" {
		return ""
	}
	if member.Role == "admin" {
		return "admin"
	}
	if member.Role != "member" {
		return ""
	}
	for _, key := range member.ModuleKeys {
		if key == "harness" {
			return "editor"
		}
	}
	return "viewer"
}

func (s *Store) HarnessIdentity(ctx context.Context, id string) (HarnessPrincipal, error) {
	u, err := s.user(ctx, id)
	if err != nil {
		return HarnessPrincipal{}, err
	}
	if !u.AccountAvailable {
		return HarnessPrincipal{}, problem(403, "CONSOLE_ACCESS_DENIED", "当前账号不可用")
	}
	member, err := s.Member(ctx, id)
	role := "viewer"
	if err != nil {
		var e *Error
		if !errors.As(err, &e) || e.Reason != "MEMBER_NOT_FOUND" {
			return HarnessPrincipal{}, err
		}
	} else {
		role = HarnessRole(&member)
	}
	if role == "" {
		return HarnessPrincipal{}, problem(403, "CONSOLE_ACCESS_DENIED", "后台访问已停用")
	}
	if u.AccountLabel == "" {
		return HarnessPrincipal{}, problem(503, "AUTH_UNAVAILABLE", "账号标识不可用")
	}
	return HarnessPrincipal{Username: u.AccountLabel, UserID: u.ID, Role: role, User: u}, nil
}

// HarnessIdentityHandler is behind live Codrive authentication. No browser role is read.
func (s *Store) HarnessIdentityHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if id == "" {
			writeError(w, r, problem(401, "SESSION_REQUIRED", "请先登录"))
			return
		}
		if s.DB == nil {
			writeError(w, r, problem(503, "AUTH_UNAVAILABLE", "后台服务未配置"))
			return
		}
		identity, err := s.HarnessIdentity(r.Context(), id)
		if err != nil {
			writeError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, 200, identity)
	}
}

// A viewer reaches only the explicit trial allowlist; administrative routes retain module admission.
func (s *Store) HarnessHandler(allowViewer bool, next http.Handler) http.Handler {
	if !allowViewer {
		return s.ModuleHandler("harness", next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if id == "" {
			writeError(w, r, problem(401, "SESSION_REQUIRED", "请先登录"))
			return
		}
		if s.DB == nil {
			writeError(w, r, problem(503, "AUTH_UNAVAILABLE", "后台服务未配置"))
			return
		}
		if _, err := s.HarnessIdentity(r.Context(), id); err != nil {
			writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}
