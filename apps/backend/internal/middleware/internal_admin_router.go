package middleware

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/router"
)

type internalAdminCredentialKey struct{}

type internalAdminCredential struct {
	count  int
	digest [sha256.Size]byte
}

type internalAdminRouter struct {
	httpx.Router
}

// NewInternalAdminRouter removes the management credential before go-zero's
// native middleware can log a rejected request, including 404/405 responses.
// Authentication remains the responsibility of each protected route.
func NewInternalAdminRouter() httpx.Router {
	return &internalAdminRouter{Router: router.NewRouter()}
}

func (r *internalAdminRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	credential := consumeInternalAdminCredential(req)
	ctx := context.WithValue(req.Context(), internalAdminCredentialKey{}, credential)
	r.Router.ServeHTTP(w, req.WithContext(ctx))
}

// Only the count and digest survive ingress; plaintext is not kept in context.
func consumeInternalAdminCredential(r *http.Request) internalAdminCredential {
	values := r.Header.Values(internalAdminTokenHeader)
	r.Header.Del(internalAdminTokenHeader)
	credential := internalAdminCredential{count: len(values)}
	if len(values) == 1 {
		credential.digest = sha256.Sum256([]byte(strings.TrimSpace(values[0])))
	}
	return credential
}
