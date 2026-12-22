package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
)

func newInternalAdminRouteTestServer(t *testing.T) (*svc.ServiceContext, *httptest.Server) {
	t.Helper()
	s := &svc.ServiceContext{}
	server, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	RegisterInnerRoutes(server, s)
	router := middleware.NewInternalAdminRouter()
	for _, route := range server.Routes() {
		if err := router.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatal(err)
		}
	}
	httpServer := httptest.NewServer(router)
	t.Cleanup(httpServer.Close)
	return s, httpServer
}

func callInternalAdminRoute(t *testing.T, server *httptest.Server, host, method, path string, values []string) (int, string) {
	t.Helper()
	target := strings.Replace(server.URL, "127.0.0.1", host, 1) + "/internal/v1" + path
	req, err := http.NewRequest(method, target, strings.NewReader("{"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer admin-route-test")
	req.Header.Set("X-User-Id", "system-admin")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	for _, value := range values {
		req.Header.Add("X-Internal-Admin-Token", value)
	}
	client := server.Client()
	client.Timeout = 5 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

func TestInternalAdminInspectionRoutesRequireToken(t *testing.T) {
	const token = "admin-route-test"
	const encrypted = "ENC(synthetic-unresolved-token)"
	s, server := newInternalAdminRouteTestServer(t)
	for _, route := range []struct {
		method, path   string
		businessStatus int
	}{
		{"PUT", "/inspection/users/probe", 400},
		{"GET", "/inspection/credentials", 503},
		{"PATCH", "/inspection/credentials/invalid-id", 400},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			for _, host := range []string{"127.0.0.1", "localhost"} {
				t.Run(host, func(t *testing.T) {
					for _, tc := range []struct {
						name, configToken string
						values            []string
						status            int
						code              string
					}{
						{"missing", token, nil, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
						{"wrong", token, []string{"wrong-token"}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
						{"duplicate", token, []string{token, token}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
						{"valid", token, []string{token}, route.businessStatus, ""},
						{"unconfigured", "", []string{token}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
						{"unresolved-ciphertext", encrypted, []string{encrypted}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
					} {
						t.Run(tc.name, func(t *testing.T) {
							s.SetLiveConfig(&config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: tc.configToken}})
							status, body := callInternalAdminRoute(t, server, host, route.method, route.path, tc.values)
							if status != tc.status || (tc.code != "" && !strings.Contains(body, tc.code)) || (tc.code == "" && strings.Contains(body, "INTERNAL_ADMIN_")) {
								t.Fatalf("status=%d want=%d code=%s body=%s", status, tc.status, tc.code, body)
							}
						})
					}
				})
			}
		})
	}
}

func TestInternalAdminDeferredRoutesPreserveExistingAccess(t *testing.T) {
	s, server := newInternalAdminRouteTestServer(t)
	for _, route := range []struct {
		method, path string
		status       int
	}{
		{"POST", "/activity/events", 400},
		{"POST", "/audit-logs", 400},
		{"POST", "/migrate/work-items", 400},
		{"GET", "/migrate/work-items/status", 500},
		{"POST", "/migrate/requirement-data", 400},
		{"POST", "/migrate/activity-comments", 400},
		{"GET", "/review-work-items/invalid-id/execution-times", 503},
		{"POST", "/review-work-items/invalid-id/recover", 400},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			for _, host := range []string{"127.0.0.1", "localhost"} {
				t.Run(host, func(t *testing.T) {
					for _, state := range []struct{ name, token string }{
						{"unconfigured", ""},
						{"configured", "admin-route-test"},
						{"unresolved-ciphertext", "ENC(synthetic-unresolved-token)"},
					} {
						t.Run(state.name, func(t *testing.T) {
							s.SetLiveConfig(&config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: state.token}})
							for _, credential := range []struct {
								name   string
								values []string
							}{
								{"without-token", nil}, {"wrong-token", []string{"wrong-token"}},
							} {
								t.Run(credential.name, func(t *testing.T) {
									status, body := callInternalAdminRoute(t, server, host, route.method, route.path, credential.values)
									if status != route.status || strings.Contains(body, "INTERNAL_ADMIN_") {
										t.Fatalf("deferred route must retain original business validation, got %d want %d body=%s", status, route.status, body)
									}
								})
							}
						})
					}
				})
			}
		})
	}
}

func TestInternalAdminMissingConfigDoesNotBlockInnerPing(t *testing.T) {
	_, server := newInternalAdminRouteTestServer(t)
	status, body := callInternalAdminRoute(t, server, "127.0.0.1", http.MethodGet, "/ping", nil)
	if status != http.StatusOK {
		t.Fatalf("ping got %d: %s", status, body)
	}
}
