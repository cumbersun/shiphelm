package larkopenapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMessageRateLimitOnlyExplicitRejection(t *testing.T) {
	for _, tc := range []struct {
		status, code int
		want         bool
	}{{429, 99991400, true}, {400, 99991400, true}, {200, 99991400, true}, {503, 99991400, false}, {500, 0, false}, {429, 0, false}} {
		t.Run(fmt.Sprintf("%d-%d", tc.status, tc.code), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "tenant_access_token") {
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"fake","expire":7200}`)
					return
				}
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"code":%d}`, tc.code)
			}))
			defer s.Close()
			c := NewClient(Config{Enabled: true, BaseURL: s.URL, AppID: "app", AppSecret: "fake"})
			_, err := c.SendMessageWithUUID(context.Background(), "chat", "chat_id", "interactive", `{}`, "intent")
			var limit *MessageRateLimitError
			if errors.As(err, &limit) != tc.want {
				t.Fatalf("classification error: %v", err)
			}
			if tc.want && limit.RetryAfterSeconds < 120 {
				t.Fatal("lost server backoff")
			}
		})
	}
}
