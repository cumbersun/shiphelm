package handler

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

const maxLocalLoginBodyBytes = 8 * 1024

// LoginLocalHandler authenticates a local account when Auth.Local is explicitly enabled.
func LoginLocalHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if svcCtx == nil {
			WriteLifecycleError(w, r, http.StatusServiceUnavailable, "auth not configured")
			return
		}
		if !svcCtx.Conf().LocalAuthEnabled() {
			WriteLifecycleError(w, r, http.StatusForbidden, "local login is disabled")
			return
		}

		var req types.AuthLoginLocalRequest
		body := io.LimitReader(r.Body, maxLocalLoginBodyBytes)
		dec := json.NewDecoder(body)
		if err := dec.Decode(&req); err != nil {
			WriteLifecycleError(w, r, http.StatusBadRequest, "invalid login request")
			return
		}

		res := logic.NewLoginLocalLogic(r.Context(), svcCtx).LoginLocal(
			req.Username,
			req.Password,
			extractClientIP(r),
		)
		if res.RetryAfter > 0 {
			secs := int(res.RetryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
		}
		if res.SetCookie != nil {
			http.SetCookie(w, res.SetCookie)
		}
		if res.HTTPStatus != http.StatusOK {
			WriteLifecycleError(w, r, res.HTTPStatus, res.ErrorMessage)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, res.Data)
	}
}

func extractClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			xff = first
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}
