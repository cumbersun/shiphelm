package middleware

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

const taskProgressServiceTokenHeader = "X-Service-Token"

// NewTaskProgressServiceAuthMiddleware protects the Backend APIs that are
// exclusively called by Data Platform's TaskEngine service identity.
func NewTaskProgressServiceAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			expected := ""
			if svcCtx != nil {
				expected = strings.TrimSpace(svcCtx.Conf().TaskProgress.ServiceToken)
			}
			supplied := strings.TrimSpace(r.Header.Get(taskProgressServiceTokenHeader))
			valid := expected != "" && supplied != "" &&
				subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) == 1
			if !valid {
				lifecyclehttp.WriteErrorWithStringCode(
					w,
					r,
					http.StatusUnauthorized,
					"TASK_PROGRESS_SERVICE_UNAUTHORIZED",
					"task progress service credential is invalid",
				)
				return
			}
			next(w, r)
		}
	}
}
