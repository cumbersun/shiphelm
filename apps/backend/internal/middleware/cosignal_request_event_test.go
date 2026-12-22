// Cosignal grant and launch secrets must not enter request event logs. @owner Codrive
package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type observedCosignalBody struct {
	io.Reader
	reads int
}

func (b *observedCosignalBody) Read(p []byte) (int, error) { b.reads++; return b.Reader.Read(p) }
func (b *observedCosignalBody) Close() error               { return nil }
func TestCosignalSecretsBypassRequestEventCapture(t *testing.T) {
	for _, path := range []string{"/internal/v1/cosignal/oauth/token", "/internal/v1/cosignal/oauth/userinfo", "/api/oauth/token", "/api/oauth/consent", "/api/oauth/revoke", "/api/integrations/competitive-research/launches/redeem", "/api/workflow-instances/i/steps/s/research-launches"} {
		t.Run(path, func(t *testing.T) {
			body := &observedCosignalBody{Reader: strings.NewReader(`{"secret":"test-only"}`)}
			r := httptest.NewRequest(http.MethodPost, path, body)
			r.ContentLength = 22
			r.Header.Set("Content-Type", "application/json")
			middleware := &RequestEventMiddleware{enabled: true, captureBody: true}
			middleware.Handle(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })(httptest.NewRecorder(), r)
			if body.reads != 0 {
				t.Fatal("credential-bearing request was captured for event logging")
			}
		})
	}
}
