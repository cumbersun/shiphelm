package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/executor"
	"gateai_aicp/apps/local-gateway/internal/handler"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
)

const legacyTestOrigin = "https://app.test"

var legacyTestRoutes = []struct{ path, method string }{
	{"/api/chat", "POST"}, {"/api/usage", "GET"}, {"/api/usage/claude/login", "POST"},
	{"/api/launch", "POST"}, {"/api/fs/ls", "POST"}, {"/api/workspace", "POST"}, {"/api/gateway/enable", "PUT"},
}

func legacyTestServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	calls := &atomic.Int32{}
	mux := http.NewServeMux()
	for _, route := range legacyTestRoutes {
		mux.HandleFunc(route.path, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusAccepted)
		})
	}
	management := maintenance.NewHandler([]string{legacyTestOrigin}, func(maintenance.Request) (*maintenance.Job, error) {
		calls.Add(1)
		return &maintenance.Job{Status: "running"}, nil
	})
	mux.Handle("/api/gateway/maintenance", management)
	mux.Handle("/api/gateway/upgrade", management)
	server := httptest.NewServer(gatewayHTTPHandler(mux, []string{legacyTestOrigin}, management, "test-local-bridge"))
	t.Cleanup(server.Close)
	return server, calls
}

func legacyNonce(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, base+"/api/gateway/maintenance", nil)
	req.Header.Set("Origin", legacyTestOrigin)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Data struct {
			Nonce string `json:"nonce"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || body.Data.Nonce == "" {
		t.Fatal("maintenance handshake failed", resp.StatusCode)
	}
	return body.Data.Nonce
}

func TestLegacyHTTPRejectsCrossSiteBeforeBusiness(t *testing.T) {
	server, calls := legacyTestServer(t)
	nonce := legacyNonce(t, server.Client(), server.URL)
	for _, route := range legacyTestRoutes {
		for _, origin := range []string{"", "null", "*", "https://evil.test", legacyTestOrigin + ".evil.test"} {
			t.Run(route.path+"/"+origin, func(t *testing.T) {
				req, _ := http.NewRequest(route.method, server.URL+route.path, strings.NewReader(`{}`))
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+nonce)
				resp, err := server.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != 403 {
					t.Errorf("untrusted origin reached business: status=%d", resp.StatusCode)
				}
				if resp.Header.Get("Access-Control-Allow-Origin") != "" {
					t.Error("untrusted origin received CORS authorization")
				}
			})
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("untrusted requests executed %d business calls", calls.Load())
	}
}

func TestLegacyHTTPProtectsReadsAndNonceDiscovery(t *testing.T) {
	server, calls := legacyTestServer(t)
	for _, route := range []string{"/api/launch?task_id=test", "/api/workspace?card_id=test", "/api/gateway/maintenance"} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, origin := range []string{"", "null", "https://evil.test"} {
				req, _ := http.NewRequest(method, server.URL+route, nil)
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
				resp, err := server.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 403 || strings.Contains(string(body), `"nonce"`) {
					t.Errorf("discovery or read leaked: %s %s %q %d", method, route, origin, resp.StatusCode)
				}
			}
		}
	}
	for _, route := range []string{"/api/launch?task_id=test", "/api/workspace?card_id=test"} {
		req, _ := http.NewRequest("GET", server.URL+route, nil)
		req.Header.Set("Origin", legacyTestOrigin)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 202 {
			t.Errorf("trusted GET still required capability: %s %d", route, resp.StatusCode)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("only the two trusted reads should reach business; calls=%d", calls.Load())
	}
}

func TestLegacyHTTPRequiresNonceAndJSON(t *testing.T) {
	server, calls := legacyTestServer(t)
	nonce := legacyNonce(t, server.Client(), server.URL)
	for _, route := range legacyTestRoutes {
		for _, auth := range []string{"", "Bearer wrong", "Bearer test-local-bridge"} {
			req, _ := http.NewRequest(route.method, server.URL+route.path, strings.NewReader(`{}`))
			req.Header.Set("Origin", legacyTestOrigin)
			req.Header.Set("Authorization", auth)
			req.Header.Set("Content-Type", "application/json")
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 403 {
				t.Errorf("%s accepted invalid nonce: %d", route.path, resp.StatusCode)
			}
		}
		if route.method == "GET" {
			continue
		}
		for _, contentType := range []string{"", "text/plain", "application/jsonp", "application/json; invalid"} {
			req, _ := http.NewRequest(route.method, server.URL+route.path, strings.NewReader(`{}`))
			req.Header.Set("Origin", legacyTestOrigin)
			req.Header.Set("Authorization", "Bearer "+nonce)
			req.Header.Set("Content-Type", contentType)
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 415 {
				t.Errorf("%s accepted MIME %q: %d", route.path, contentType, resp.StatusCode)
			}
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("rejected requests executed %d business calls", calls.Load())
	}
}

func TestLegacyHTTPPreflightRejectsUnknownOriginWithoutBusiness(t *testing.T) {
	server, calls := legacyTestServer(t)
	for _, path := range []string{"/api/chat", "/api/gateway/maintenance", "/api/gateway/upgrade"} {
		req, _ := http.NewRequest("OPTIONS", server.URL+path, nil)
		req.Header.Set("Origin", "https://evil.test")
		req.Header.Set("Access-Control-Request-Method", "POST")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Errorf("%s unknown preflight allowed: %d", path, resp.StatusCode)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("preflight executed business")
	}
}

func TestLegacyHTTPTrustedRequestsAndPreflight(t *testing.T) {
	server, calls := legacyTestServer(t)
	for _, base := range []string{server.URL, strings.Replace(server.URL, "127.0.0.1", "localhost", 1)} {
		nonce := legacyNonce(t, server.Client(), base)
		for _, route := range legacyTestRoutes {
			req, _ := http.NewRequest("OPTIONS", base+route.path, nil)
			req.Header.Set("Origin", legacyTestOrigin)
			req.Header.Set("Access-Control-Request-Method", route.method)
			req.Header.Set("Access-Control-Request-Headers", "authorization, content-type, x-user-id")
			req.Header.Set("Access-Control-Request-Private-Network", "true")
			before := calls.Load()
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != legacyTestOrigin || resp.Header.Get("Access-Control-Allow-Private-Network") != "true" || calls.Load() != before {
				t.Fatalf("valid preflight %s: status=%d calls=%d", route.path, resp.StatusCode, calls.Load())
			}
			req, _ = http.NewRequest(route.method, base+route.path, strings.NewReader(`{}`))
			req.Header.Set("Origin", legacyTestOrigin)
			req.Header.Set("Authorization", "Bearer "+nonce)
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
			resp, err = server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 202 || calls.Load() != before+1 {
				t.Fatalf("valid %s reached business %d times, status=%d", route.path, calls.Load()-before, resp.StatusCode)
			}
		}
		for _, path := range []string{"/api/gateway/maintenance", "/api/gateway/upgrade"} {
			req, _ := http.NewRequest("POST", base+path, strings.NewReader(`{"action":"update"}`))
			req.Header.Set("Origin", legacyTestOrigin)
			req.Header.Set("Authorization", "Bearer "+nonce)
			req.Header.Set("Content-Type", "application/json")
			before := calls.Load()
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 200 || calls.Load() != before+1 {
				t.Fatalf("maintenance %s regression: status=%d", path, resp.StatusCode)
			}
		}
	}
}

func TestLegacyHTTPRejectsHostAndNormalizedPathBypasses(t *testing.T) {
	server, calls := legacyTestServer(t)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, route := range []string{"/api/chat", "/api/gateway/maintenance", "/api/gateway/upgrade"} {
		for _, method := range []string{"GET", "POST", "OPTIONS"} {
			if route == "/api/gateway/upgrade" && method == "GET" {
				continue
			}
			req, _ := http.NewRequest(method, server.URL+route, strings.NewReader(`{}`))
			req.Host = "attacker.test:18082"
			req.Header.Set("Origin", legacyTestOrigin)
			req.Header.Set("X-Forwarded-Host", "localhost:18082")
			req.Header.Set("Access-Control-Request-Method", "POST")
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 403 {
				t.Errorf("untrusted Host %s %s: %d", method, route, resp.StatusCode)
			}
		}
	}
	for _, route := range []string{"/%61pi/chat", "/api/%63hat", "/api%2fchat", "/api//chat", "/api/./chat", "/api/other/../chat", "/api/chat/", "/api/%2e/chat", "/api//gateway/maintenance"} {
		req, _ := http.NewRequest("POST", server.URL+route, strings.NewReader(`{}`))
		req.Header.Set("Origin", legacyTestOrigin)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Errorf("path normalization bypass %s: %d", route, resp.StatusCode)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("bypass executed business")
	}
}

func TestLegacyHTTPLeavesOtherProtocolsAndProbesUnchanged(t *testing.T) {
	management := maintenance.NewHandler(nil, nil)
	mux := http.NewServeMux()
	for _, route := range []string{"/api/health", "/api/gateway/status", "/api/gateway/version", "/api/execution/v1/ws", "/api/gateway/environment", "/api/vibe/events"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer other-protocol" {
				t.Error("unrelated authorization was consumed")
			}
			w.WriteHeader(202)
		})
	}
	server := httptest.NewServer(gatewayHTTPHandler(mux, []string{"https://existing-protocol.test"}, management, "native"))
	defer server.Close()
	for _, route := range []string{"/api/health", "/api/gateway/status", "/api/gateway/version", "/api/execution/v1/ws", "/api/gateway/environment", "/api/vibe/events"} {
		req, _ := http.NewRequest("GET", server.URL+route, nil)
		req.Header.Set("Origin", "https://existing-protocol.test")
		req.Header.Set("Authorization", "Bearer other-protocol")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 202 {
			t.Fatalf("unrelated %s changed: %d", route, resp.StatusCode)
		}
	}
}

type readScopeProgress struct{ handler.LaunchPipeline }

func (readScopeProgress) GetProgress(taskID string) *executor.TaskStatus {
	return &executor.TaskStatus{TaskID: taskID, Status: "success", Stage: "completed", Progress: 100}
}

func TestLegacyHTTPRealRoutesUseBoundaryWithoutLaunchingTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	enabled := false
	mux := http.NewServeMux()
	registerLegacyRoutes(mux, &handler.LaunchHandler{Pipeline: readScopeProgress{}}, &handler.GatewayHandler{Enabled: &enabled})
	management := maintenance.NewHandler([]string{legacyTestOrigin}, nil)
	mux.Handle("/api/gateway/maintenance", management)
	server := httptest.NewServer(gatewayHTTPHandler(mux, []string{legacyTestOrigin}, management, "test-native"))
	defer server.Close()
	for _, route := range legacyTestRoutes {
		req, _ := http.NewRequest(route.method, server.URL+route.path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", legacyTestOrigin)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Fatalf("actual route %s was not protected: %d", route.path, resp.StatusCode)
		}
	}
	if enabled {
		t.Fatal("unauthorized request changed enable state")
	}
	if _, err := os.Stat(filepath.Join(home, ".shiphelm-gateway", "workspace.json")); !os.IsNotExist(err) {
		t.Fatal("unauthorized workspace request wrote state")
	}
	nonce := legacyNonce(t, server.Client(), server.URL)
	for _, tc := range []struct {
		method, path, body string
		code               int
	}{
		{"POST", "/api/chat", `{}`, 400},
		{"POST", "/api/launch", `{}`, 400},
		{"GET", "/api/launch", ``, 400},
		{"GET", "/api/launch?task_id=read-scope-task", ``, 200},
		{"POST", "/api/fs/ls", `{"path":` + strconvQuote(home) + `}`, 200},
		{"POST", "/api/workspace", `{"card_id":"test-card","working_dir":` + strconvQuote(home) + `}`, 200},
		{"GET", "/api/workspace?card_id=test-card", ``, 200},
		{"PUT", "/api/gateway/enable", `{"enabled":true}`, 200},
	} {
		req, _ := http.NewRequest(tc.method, server.URL+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Origin", legacyTestOrigin)
		if tc.method != http.MethodGet {
			req.Header.Set("Authorization", "Bearer "+nonce)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User-Id", "test-user")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.code {
			t.Errorf("actual %s %s got %d: %s", tc.method, tc.path, resp.StatusCode, body)
		}
		if tc.method == http.MethodGet && tc.code == http.StatusOK {
			var response struct {
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(body, &response); err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(tc.path, "/api/launch?") && (response.Data["task_id"] != "read-scope-task" || response.Data["progress"] != float64(100)) {
				t.Errorf("progress was not returned without nonce: %s", body)
			}
			if strings.HasPrefix(tc.path, "/api/workspace?") && response.Data["working_dir"] != home {
				t.Errorf("saved workspace was not returned without nonce: %s", body)
			}
		}
	}
	if !enabled {
		t.Fatal("authorized enable did not change state")
	}
	req, _ := http.NewRequest("PUT", server.URL+"/api/gateway/enable", strings.NewReader(`{"enabled":false}`))
	req.Header.Set("Authorization", "Bearer test-native")
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || enabled {
		t.Fatal("native disable regression")
	}
}

func strconvQuote(value string) string { b, _ := json.Marshal(value); return string(b) }
