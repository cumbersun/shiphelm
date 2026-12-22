package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

const internalAdminTokenHeader = "X-Internal-Admin-Token"

// NewInternalAdminAuthMiddleware authenticates privileged management calls.
// The ingress router supplies a digest after removing the original header.
// Direct handler calls consume the header here instead. Platform and developer
// identities are not substitutes for this separate service credential.
func NewInternalAdminAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			credential, captured := r.Context().Value(internalAdminCredentialKey{}).(internalAdminCredential)
			if !captured {
				credential = consumeInternalAdminCredential(r)
			}
			expected := strings.TrimSpace(svcCtx.Conf().InternalAdmin.ServiceToken)
			// An unresolved encrypted value is unavailable configuration, never a
			// usable credential, even when the client sends that same ciphertext.
			if expected == "" || strings.Contains(strings.ToUpper(expected), "ENC(") {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable,
					"INTERNAL_ADMIN_AUTH_UNAVAILABLE", "internal admin authentication is not configured")
				return
			}
			expectedDigest := sha256.Sum256([]byte(expected))
			valid := credential.count == 1 && subtle.ConstantTimeCompare(expectedDigest[:], credential.digest[:]) == 1
			if !valid {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized,
					"INTERNAL_ADMIN_UNAUTHORIZED", "internal admin credential is invalid")
				return
			}
			next(w, r)
		}
	}
}
