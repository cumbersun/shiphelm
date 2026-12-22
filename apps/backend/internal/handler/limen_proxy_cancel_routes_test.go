package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
)

func TestLimenCancelRegisteredRoutePreservesSDKContract(t *testing.T) {
	const path = "/api/abee/limen/threads/thread-1/runs/run-1/cancel"
	const space = "97652103-d247-43a6-a168-3753e38943eb"
	for _, tc := range []struct {
		name, user, claimedUser string
		wantStatus              int
	}{
		{"authenticated", "user-1", "user-1", http.StatusAccepted},
		{"identity-spoof-rejected", "user-1", "another-user", http.StatusForbidden},
		{"missing-user-fails-closed", "", "", http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/limen/api/v1/threads/thread-1/runs/run-1/cancel" || r.URL.RawQuery != "wait=0&action=interrupt" {
					t.Errorf("unexpected SDK request: %s %s", r.Method, r.URL.String())
				}
				for key, want := range map[string]string{
					"X-Gate-User-Id": tc.user, "X-Limen-Codrive-Space-Id": space,
					"X-Limen-Codrive-Token": "test-session", "X-Limen-Token": "test-business",
				} {
					if got := r.Header.Get(key); got != want {
						t.Errorf("%s = %q, want %q", key, got, want)
					}
				}
				body, _ := io.ReadAll(r.Body)
				if string(body) != "{}" {
					t.Errorf("body changed: %q", body)
				}
				w.Header().Set("Content-Location", "/threads/thread-1/runs/run-1")
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"status":"cancelled"}`))
			}))
			defer upstream.Close()
			cfg := config.Config{}
			cfg.Mode = "dev"
			cfg.Auth.DisableMiddleware = true
			cfg.Auth.HookUserId = tc.user // Test identity dependency; production middleware remains on the registered route.
			cfg.Limen.BaseURL = upstream.URL
			cfg.Limen.DebugToken = "test-session"
			cfg.Limen.Token = "test-business"
			srv := rest.MustNewServer(rest.RestConf{})
			RegisterOuterRoutes(srv, &svc.ServiceContext{Config: cfg, ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}})
			route := findRoute(srv.Routes(), http.MethodPost, "/api/abee/limen/threads/:id/runs/:runId/cancel")
			if route == nil {
				t.Fatal("SDK cancel endpoint is missing from the actual authenticated outer routes")
			}
			r := router.NewRouter()
			if err := r.Handle(route.Method, route.Path, http.HandlerFunc(route.Handler)); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, path+"?wait=0&action=interrupt", strings.NewReader("{}"))
			req.Header.Set("X-User-Id", tc.claimedUser)
			req.Header.Set("X-Gate-User-Id", "forged")
			req.Header.Set("X-Limen-Token", "forged")
			req.Header.Set("X-Limen-Codrive-Space-Id", space)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusAccepted {
				if calls != 1 || rec.Header().Get("Content-Location") != "/threads/thread-1/runs/run-1" || rec.Body.String() != `{"status":"cancelled"}` {
					t.Fatalf("SDK response changed: calls=%d headers=%v body=%s", calls, rec.Header(), rec.Body.String())
				}
			} else if calls != 0 {
				t.Fatal("rejected request reached upstream")
			}
		})
	}
}
