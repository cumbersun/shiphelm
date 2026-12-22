package larkopenapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTodoRateLimitStructuredRefusal(t *testing.T) {
	for _, status := range []int{200, 400, 429, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"fixture","expire":7200}`)
					return
				}
				w.Header().Set("x-ogw-ratelimit-reset", "120")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"code":99991400}`)
			}))
			defer srv.Close()
			c := NewClient(Config{Enabled: true, BaseURL: srv.URL, AppID: "fixture", AppSecret: "fixture", TimeoutSeconds: 2})
			_, err := c.todoTaskRequest(context.Background(), http.MethodPost, "", map[string]string{}, true)
			var rate *TodoTaskRateLimitError
			got := errors.As(err, &rate)
			want := status == 200 || status == 400 || status == 429
			if got != want {
				t.Fatalf("status=%d classified=%v want=%v", status, got, want)
			}
			if got && status != 200 && rate.RetryAfterSeconds != 120 {
				t.Fatal("server delay ignored", rate.RetryAfterSeconds)
			}
		})
	}
}
