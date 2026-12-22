package limensandbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReleaseContract(t *testing.T) {
	for _, expert := range []string{"codrive_abee_daily_editor", "codrive_abee_todo_extract", "codrive_abee_todo_review", "codrive_abee_lark_todo_query", "codrive_abee_daily_ordinary_summary", "codrive_abee", "codrive_abee_daily_summary", "codrive_abee_daily_verify", "codrive_req_check"} {
		t.Run(expert, func(t *testing.T) {
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != "DELETE" || r.URL.Path != "/limen/sandbox/v1/k8s/session/pod" {
					t.Errorf("wrong endpoint: %s %s", r.Method, r.URL.Path)
				}
				var body struct {
					Session Session `json:"session"`
					Force   *bool   `json:"force"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Session != (Session{AccountID: "default", UserID: "user", ThreadID: "thread"}) || body.Force == nil || *body.Force {
					t.Errorf("unsafe session/force: %+v", body)
				}
				if r.Header.Get("X-Limen-Codrive-Token") != "" {
					t.Error("must not forward user credential to Sandbox")
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"code":0,"data":{"status":"not_found"}}`))
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := Release(ctx, server.URL, expert, Session{UserID: "user", ThreadID: "thread"}); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("cleanup missing, including cancelled caller context")
			}
		})
	}
}

func TestReleaseRejectsFailuresAndSkipsOutOfScope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"busy", 409, `{"code":1004,"data":{"reason":"in_flight"}}`},
		{"business error", 200, `{"code":1001}`}, {"missing code", 200, `{}`}, {"invalid response", 200, `oops`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			if err := Release(context.Background(), server.URL, "codrive_abee", Session{UserID: "u", ThreadID: "t"}); err == nil {
				t.Fatal("failure accepted")
			}
			if calls != 1 {
				t.Fatal("must not force/retry a busy session")
			}
			for _, expert := range []string{"", "other_expert"} {
				if err := Release(context.Background(), server.URL, expert, Session{UserID: "u", ThreadID: "t"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := Release(context.Background(), server.URL, "codrive_abee", Session{ThreadID: "t"}); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatal("out of scope or missing identity must not delete")
			}
		})
	}
}
