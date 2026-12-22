package ishadminproxy

import (
	"fmt"
	zerohandler "github.com/zeromicro/go-zero/rest/handler"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProxyForwardsAssetManagementRoutes(t *testing.T) {
	const payload = `{"expert":"accepted"}`
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != payload || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("Auth-Token") != "verified-session" || r.Header.Get("X-CSRF-Token") != "csrf" {
			t.Error("request identity, CSRF or body changed")
		}
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	p, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified-session", nil })
	paths := []string{"experts/read", "experts/create", "experts/copy", "imports/preview", "imports/commit", "experts/lifecycle", "experts/lifecycle/change"}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://codrive-test.example"+Prefix+"/api/"+path, strings.NewReader(payload))
			req.Header.Set("Origin", "https://codrive-test.example")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", "csrf")
			req.Header.Set("Auth-Username", "forged")
			rec := httptest.NewRecorder()
			p.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("route not forwarded: %d", rec.Code)
			}
		})
	}
	if calls != len(paths) {
		t.Fatalf("forwarded %d of %d routes", calls, len(paths))
	}
}

func TestProxyForwardsAuthenticatedTrialArtifactDownload(t *testing.T) {
	const path = Prefix + "/api/trial/files/download"
	const payload = `{"threadId":"fixture","expert":"accepted","id":"run","spaceId":"","path":"/mnt/user-data/outputs/fixture.json"}`
	const content = "{\"result\":\"原产物\"}\r\n"
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != payload || r.URL.Path != path || r.Header.Get("Auth-Token") != "verified-session" || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("X-CSRF-Token") != "csrf" {
			t.Error("download context or verified identity changed")
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="fixture.json"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		io.WriteString(w, content)
	}))
	defer upstream.Close()
	p, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified-session", nil })
	req := httptest.NewRequest(http.MethodPost, "https://codrive-test.example"+path, strings.NewReader(payload))
	req.Header.Set("Origin", "https://codrive-test.example")
	req.Header.Set("X-CSRF-Token", "csrf")
	req.Header.Set("Auth-Username", "forged")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != content || rec.Header().Get("Content-Disposition") != `attachment; filename="fixture.json"` || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download not preserved: status=%d", rec.Code)
	}
	for _, rejected := range []string{path + "/extra", Prefix + "/api/trial/files/delete"} {
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "https://codrive-test.example"+rejected, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unexpected route exposed: %d", rec.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("unexpected upstream calls: %d", calls)
	}
}

func TestProxyAppliesEndpointPayloadLimitsBeforeForwarding(t *testing.T) {
	for _, tc := range []struct {
		path  string
		limit int
	}{
		{"imports/preview", 3 * 1024 * 1024},
		{"imports/commit", 3 * 1024 * 1024},
		{"drafts/save", 2 * 1024 * 1024},
		{"drafts/publish-live", 2 * 1024 * 1024},
		{"subagents/save", 2 * 1024 * 1024},
		{"trial/run", 256 * 1024},
	} {
		t.Run(tc.path, func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || len(body) != tc.limit {
					t.Error("bounded body was truncated or rejected")
				}
				calls++
			}))
			defer upstream.Close()
			p, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified-session", nil })
			for _, extra := range []int{0, 1} {
				for _, chunked := range []bool{false, true} {
					req := httptest.NewRequest(http.MethodPost, "https://codrive-test.example"+Prefix+"/api/"+tc.path, strings.NewReader(strings.Repeat("a", tc.limit+extra)))
					if chunked {
						req.ContentLength = -1
						req.TransferEncoding = []string{"chunked"}
					}
					req.Header.Set("Origin", "https://codrive-test.example")
					rec := httptest.NewRecorder()
					p.ServeHTTP(rec, req)
					want := http.StatusOK
					if extra > 0 {
						want = http.StatusRequestEntityTooLarge
					}
					if rec.Code != want {
						t.Fatalf("extra=%d chunked=%t status=%d want=%d", extra, chunked, rec.Code, want)
					}
				}
			}
			if calls != 2 {
				t.Fatalf("oversized body reached upstream: %d requests", calls)
			}
		})
	}
}

func TestProxyUsesConfiguredUpstreamAndVerifiedIdentity(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		if r.Host != "codrive-test.example" {
			t.Errorf("wrong host")
		}
		w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	p, err := New(upstream.URL, "https://codrive-test.example", func(r *http.Request) (string, string, error) { return "alice", "verified-session", nil })
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "https://codrive-test.example/api/ish/admin/api/login", nil)
	req.Host = "internal-codrive-gateway.example" // Existing ingress may rewrite Host; target Host is fixed by configuration.
	req.Header.Set("Origin", "https://codrive-test.example")
	req.Header.Set("Auth-Username", "mallory")
	req.Header.Set("Auth-Token", "forged")
	req.Header.Set("Authorization", "Bearer forged")
	req.Header.Set("Cookie", "aicp_token=private; __Host-ish_admin=admin-session")
	req.Header.Set("X-Admin-Role", "admin")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if got.Get("Auth-Username") != "alice" || got.Get("Auth-Token") != "verified-session" || got.Get("Authorization") != "" || got.Get("X-Admin-Role") != "" || got.Get("Cookie") != "__Host-ish_admin=admin-session" {
		t.Fatal("identity or cookie isolation failed")
	}
}
func TestProxyRejectsUnapprovedPathsOriginsAndAnonymousRequests(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer upstream.Close()
	p, _ := New(upstream.URL, "https://codrive-test.example", func(r *http.Request) (string, string, error) { return "", "", nil })
	for _, path := range []string{"/api/ish/admin/", "/api/ish/admin/api/login", "/api/ish/admin/../../secret", "/ish/api/v1/threads"} {
		req := httptest.NewRequest("POST", "https://codrive-test.example"+path, nil)
		req.Header.Set("Origin", "https://codrive-prod.example")
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		if rec.Code < 400 {
			t.Fatal("unexpected admission")
		}
	}
	req := httptest.NewRequest("GET", "https://codrive-test.example/api/ish/admin/", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("anonymous status %d", rec.Code)
	}
	if calls != 0 {
		t.Fatal("rejection reached upstream")
	}
	for _, target := range []string{"", "https://user:secret@ish.example", "https://ish.example/path", "https://ish.example?target=x"} {
		if _, err := New(target, "https://codrive-test.example", nil); err == nil {
			t.Fatal("invalid target accepted")
		}
	}
}

func TestProxyReplacesIdentityOnEveryManagementRequest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Auth-Username") != "bob" || r.Header.Get("Auth-Token") != "bob-session" {
			t.Error("current verified identity missing")
		}
	}))
	defer upstream.Close()
	p, _ := New(upstream.URL, "https://codrive-test.example", func(r *http.Request) (string, string, error) { return "bob", "bob-session", nil })
	for _, path := range []string{"me", "catalog", "debug/status"} {
		method := "GET"
		if path == "debug/status" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "https://codrive-test.example"+Prefix+"/api/"+path, nil)
		req.Header.Set("Origin", "https://codrive-test.example")
		req.Header.Set("Auth-Username", "alice")
		req.Header.Set("Auth-Token", "alice-session")
		p.ServeHTTP(httptest.NewRecorder(), req)
	}
}

func TestProxyForwardsOriginalExpertZipAfterAuthentication(t *testing.T) {
	const payload = `{"baseVersion":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","expert":"original"}`
	zip := []byte{'P', 'K', 3, 4, 0, 255, 13, 10}
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != payload || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("Auth-Token") != "verified-session" || r.Header.Get("X-CSRF-Token") != "csrf" {
			t.Error("export identity, CSRF or selected version changed")
		}
		calls++
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="original-aaaaaaaaaaaa.zip"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(zip)
	}))
	defer upstream.Close()
	p, err := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified-session", nil })
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://codrive-test.example"+Prefix+"/api/experts/export", strings.NewReader(payload))
	req.Header.Set("Origin", "https://codrive-test.example")
	req.Header.Set("X-CSRF-Token", "csrf")
	req.Header.Set("Auth-Username", "forged")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || calls != 1 || string(rec.Body.Bytes()) != string(zip) || rec.Header().Get("Content-Type") != "application/zip" || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Disposition") != `attachment; filename="original-aaaaaaaaaaaa.zip"` {
		t.Fatalf("original ZIP download not preserved: status=%d calls=%d", rec.Code, calls)
	}
}

func TestProxyForwardsSystemMcpRoutesWithVerifiedIdentity(t *testing.T) {
	for _, action := range []string{"list", "read", "sync", "save", "archive"} {
		t.Run(action, func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				body, _ := io.ReadAll(r.Body)
				if string(body) != `{"key":"codrive"}` || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("Auth-Token") != "verified-session" || r.Header.Get("X-CSRF-Token") != "csrf" {
					t.Error("management request contract changed")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"outcome":"busy"}`))
			}))
			defer upstream.Close()
			proxy, err := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified-session", nil })
			if err != nil {
				t.Fatal(err)
			}
			for _, allowed := range []bool{false, true} {
				req := httptest.NewRequest(http.MethodPost, "https://codrive-test.example"+Prefix+"/api/system-mcps/"+action, strings.NewReader(`{"key":"codrive"}`))
				req.Header.Set("Origin", "https://untrusted.example")
				if allowed {
					req.Header.Set("Origin", "https://codrive-test.example")
				}
				req.Header.Set("Auth-Username", "forged")
				req.Header.Set("X-CSRF-Token", "csrf")
				rec := httptest.NewRecorder()
				proxy.ServeHTTP(rec, req)
				if !allowed {
					if rec.Code != http.StatusForbidden || calls != 0 {
						t.Fatalf("origin not rejected: %d calls=%d", rec.Code, calls)
					}
					continue
				}
				if rec.Code != http.StatusOK || rec.Body.String() != `{"outcome":"busy"}` || calls != 1 {
					t.Fatalf("system MCP route not preserved: status=%d calls=%d", rec.Code, calls)
				}
			}
		})
	}
}

func TestExtensionlessAssetsKeepAuthenticationAndExactAllowlist(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != Prefix+"/assets/script" && r.URL.Path != Prefix+"/assets/style" {
			t.Errorf("unexpected asset path %s", r.URL.Path)
		}
		if r.Header.Get("Auth-Token") != "" {
			t.Error("asset leaked user execution token")
		}
		w.Write([]byte("asset"))
	}))
	defer upstream.Close()
	for _, authenticated := range []bool{false, true} {
		proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) {
			if authenticated {
				return "alice", "session", nil
			}
			return "", "", nil
		})
		for _, suffix := range []string{"script", "style", "unknown"} {
			rec := httptest.NewRecorder()
			proxy.ServeHTTP(rec, httptest.NewRequest("GET", "https://codrive-test.example"+Prefix+"/assets/"+suffix, nil))
			want := 401
			if authenticated {
				want = 200
			}
			if suffix == "unknown" {
				want = 404
			}
			if rec.Code != want {
				t.Fatalf("auth=%t asset=%s: got %d want %d", authenticated, suffix, rec.Code, want)
			}
		}
	}
	if calls != 2 {
		t.Fatalf("unexpected upstream calls %d", calls)
	}
}

func TestChunkedResponsesPreserveStatusThroughTimeoutMiddleware(t *testing.T) {
	for _, status := range []int{200, 401, 403, 409, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			const body = `{"error":"ISH_ADMIN_SESSION_DENIED"}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				w.(http.Flusher).Flush()
				_, _ = io.WriteString(w, body)
			}))
			defer upstream.Close()
			proxy, err := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "session", nil })
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(zerohandler.TimeoutHandler(time.Second)(proxy))
			defer server.Close()
			response, err := http.Get(server.URL + Prefix + "/api/me")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			actual, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != status || string(actual) != body {
				t.Fatalf("status=%d want=%d body=%s", response.StatusCode, status, actual)
			}
		})
	}
}

func TestOrdinaryHarnessTrialAllowlistDoesNotIncludeManagement(t *testing.T) {
	for _, path := range []string{"catalog", "public-config", "login", "logout", "me", "trial/run", "trial/status", "trial/history", "trial/uploads", "trial/uploads/preview", "trial/files/download"} {
		method := "POST"
		if path == "catalog" || path == "public-config" || path == "me" {
			method = "GET"
		}
		if !IsTrialRoute(Prefix+"/api/"+path, method) {
			t.Fatalf("trial path denied %s", path)
		}
	}
	for _, path := range []string{"experts/read", "experts/export", "drafts/save", "drafts/publish-live", "experts/access/save", "skills/read", "system-mcps/list", "trial/not-a-route"} {
		if IsTrialRoute(Prefix+"/api/"+path, "POST") {
			t.Fatalf("management or unknown path allowed %s", path)
		}
	}
	if IsTrialRoute(Prefix+"/api/catalog", "POST") {
		t.Fatal("wrong method allowed")
	}
}
