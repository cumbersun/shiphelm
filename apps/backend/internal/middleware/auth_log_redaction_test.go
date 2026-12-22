package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type redactionAuthCenter struct {
	fakeAuthCenter
	verify func(string) error
}

func (c redactionAuthCenter) VerifyToken(_ context.Context, token string) (string, string, string, error) {
	return "user", "session", "user-1", c.verify(token)
}

func TestAuthLogRedactionPreservesAuthentication(t *testing.T) {
	for _, credential := range []string{"cookie", "bearer"} {
		for _, status := range []int{http.StatusNoContent, http.StatusServiceUnavailable, http.StatusUnauthorized} {
			t.Run(credential+http.StatusText(status), func(t *testing.T) {
				const secret = "synthetic-credential-do-not-log"
				verified := false
				s := &svc.ServiceContext{AuthCenter: redactionAuthCenter{verify: func(token string) error {
					verified = true
					if token != secret {
						t.Fatal("authentication did not receive original credential")
					}
					if status == http.StatusUnauthorized {
						return errors.New("unauthorized")
					}
					return nil
				}}}
				s.UsersModel = &inspectionUsersFake{row: &model.Users{Id: "user-1", Status: "ACTIVE"}}
				r := httptest.NewRequest("GET", "/api/user/me", nil)
				if credential == "cookie" {
					r.AddCookie(&http.Cookie{Name: "aicp_token", Value: secret})
				} else {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				r.Header.Set("X-Request-Id", "safe-coordinate")
				called := false
				w := httptest.NewRecorder()
				NewAuthMiddleware(s)(func(w http.ResponseWriter, next *http.Request) {
					called = true
					if next.Header.Get("X-Request-Id") != "safe-coordinate" {
						t.Fatal("lost request metadata")
					}
					if readToken(next, "aicp_token") != secret {
						t.Fatal("downstream credential changed")
					}
					w.WriteHeader(status)
				})(w, r)
				if !verified || w.Code != status || called != (status != http.StatusUnauthorized) {
					t.Fatalf("verified=%v status=%d called=%v", verified, w.Code, called)
				}
				dump, err := httputil.DumpRequest(r, false)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(dump), secret) {
					t.Fatal("outer request log exposes credential")
				}
			})
		}
	}
}
