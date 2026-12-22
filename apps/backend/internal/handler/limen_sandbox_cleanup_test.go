package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestProxyReleasesSandboxAfterResponseWithoutChangingProtocol(t *testing.T) {
	for _, expert := range []string{"codrive_abee_todo_extract", "codrive_abee_todo_review", "codrive_abee_lark_todo_query", "codrive_abee_daily_ordinary_summary", "codrive_abee", "codrive_abee_daily_summary", "codrive_abee_daily_verify", "codrive_req_check", "other_expert"} {
		t.Run(expert, func(t *testing.T) {
			body := `{"config":{"configurable":{"expert_mode":["` + expert + `"]}},"input":{"messages":[]}}`
			result := "event: values\ndata: {\"messages\":[]}\n\n"
			calls := 0
			output := httptest.NewRecorder()
			sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if output.Body.String() != result {
					t.Error("cleanup ran before stream delivered")
				}
				var request struct {
					Session struct {
						AccountID string `json:"account_id"`
						UserID    string `json:"user_id"`
						ThreadID  string `json:"thread_id"`
					} `json:"session"`
					Force bool `json:"force"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Session.AccountID != "default" || request.Session.UserID != "user" || request.Session.ThreadID != "thread" || request.Force {
					t.Errorf("incorrect session: %+v", request)
				}
				// A cleanup failure must preserve the successful business response.
				w.WriteHeader(409)
			}))
			defer sandbox.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if string(raw) != body {
					t.Error("proxy altered body")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, result)
			}))
			defer upstream.Close()
			service := &svc.ServiceContext{Config: config.Config{Limen: config.LimenConf{BaseURL: upstream.URL, SandboxBaseURL: sandbox.URL, DebugToken: "local-test"}}}
			request := httptest.NewRequest("POST", "/api/abee/limen/threads/thread/runs/stream", strings.NewReader(body))
			request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, "user"))
			LimenProxyHandler(service).ServeHTTP(output, request)
			expected := 1
			if expert == "other_expert" {
				expected = 0
			}
			if calls != expected || output.Code != 200 || output.Body.String() != result {
				t.Fatalf("calls=%d status=%d output=%q", calls, output.Code, output.Body.String())
			}
		})
	}
}

func TestProxyDeniedRunMustNotDeleteSandbox(t *testing.T) {
	calls := 0
	sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write([]byte(`{"code":0}`)) }))
	defer sandbox.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer upstream.Close()
	service := &svc.ServiceContext{Config: config.Config{Limen: config.LimenConf{BaseURL: upstream.URL, SandboxBaseURL: sandbox.URL, DebugToken: "test"}}}
	req := httptest.NewRequest("POST", "/api/abee/limen/threads/someone-elses-thread/runs/stream", strings.NewReader(`{"config":{"configurable":{"expert_mode":["codrive_abee"]}}}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user"))
	result := httptest.NewRecorder()
	LimenProxyHandler(service).ServeHTTP(result, req)
	if result.Code != 403 || calls != 0 {
		t.Fatalf("denied run status=%d cleanup=%d", result.Code, calls)
	}
}

func TestSandboxCleanupSkipsNonRunAndAmbiguousExpertsPreservingBody(t *testing.T) {
	calls := 0
	sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write([]byte(`{"code":0}`)) }))
	defer sandbox.Close()
	for _, tc := range []struct{ name, method, path, body string }{
		{"files", "GET", "/api/abee/limen/threads/t/files/download", `{"config":{"configurable":{"expert_mode":["codrive_abee"]}}}`},
		{"threads", "POST", "/api/abee/limen/threads", `{"config":{"configurable":{"expert_mode":["codrive_abee"]}}}`},
		{"mixed experts", "POST", "/api/abee/limen/threads/t/runs/stream", `{"config":{"configurable":{"expert_mode":["codrive_abee","unrelated"]}}}`},
		{"resume without explicit expert", "POST", "/api/abee/limen/threads/t/runs/wait", `{"command":{"resume":true}}`},
		{"invalid JSON", "POST", "/api/abee/limen/threads/t/runs/stream", `{"config":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			request.Header.Set("X-Gate-User-Id", "user")
			cleanup := sandboxRunCleanup(request, sandbox.URL)
			got, err := io.ReadAll(request.Body)
			if err != nil || string(got) != tc.body {
				t.Fatalf("body changed: %q %v", got, err)
			}
			cleanup()
		})
	}
	if calls != 0 {
		t.Fatalf("out of scope cleanup requests=%d", calls)
	}
}
