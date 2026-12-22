package console

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

// ModuleHandler authorizes the current membership on every request, including
// legacy management URLs. ISH still enforces its independent asset permissions.
func (s *Store) ModuleHandler(key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if actor == "" {
			writeError(w, r, problem(401, "SESSION_REQUIRED", "请先登录"))
			return
		}
		if s.DB == nil {
			writeError(w, r, problem(503, "AUTH_UNAVAILABLE", "后台服务未配置"))
			return
		}
		if err := s.AuthorizeModule(r.Context(), actor, key); err != nil {
			writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}
