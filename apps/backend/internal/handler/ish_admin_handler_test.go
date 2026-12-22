package handler

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/router"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestISHAdminRoutesDisableEntryOrRedirectToConsole(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		sc := &svc.ServiceContext{Config: config.Config{ISHAdmin: config.ISHAdminConf{Enabled: enabled, BaseURL: "http://127.0.0.1:1", PublicOrigin: "https://codrive-test.example"}}}
		found := false
		for _, route := range ishAdminRoutes(sc) {
			if route.Path == "/api/ish/admin/" {
				found = true
				req := httptest.NewRequest("GET", "https://codrive-test.example/api/ish/admin/", nil)
				w := httptest.NewRecorder()
				route.Handler(w, req)
				want := 404
				if enabled {
					want = 302 // The landing page contains no data; Console authenticates at the destination.
				}
				if w.Code != want {
					t.Fatalf("enabled=%v got %d", enabled, w.Code)
				}
			}
		}
		if !found {
			t.Fatal("management route absent")
		}
	}
}

func TestISHAdminRoutesRegisterWithRealRouter(t *testing.T) {
	sc := &svc.ServiceContext{Config: config.Config{ISHAdmin: config.ISHAdminConf{Enabled: true, BaseURL: "http://127.0.0.1:1", PublicOrigin: "https://codrive-test.example"}}}
	r := router.NewRouter()
	for _, route := range ishAdminRoutes(sc) {
		if err := r.Handle(route.Method, route.Path, http.HandlerFunc(route.Handler)); err != nil {
			t.Fatalf("register %s: %v", route.Path, err)
		}
	}
	for _, path := range []string{"/api/ish/admin", "/api/ish/admin/", "/api/ish/admin/app.js", "/api/ish/admin/api/me", "/api/ish/admin/assets/chat/script", "/api/ish/admin/assets/chat/entry-abc-js"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "https://codrive-test.example"+path, nil))
		want := 503
		if path == "/api/ish/admin" || path == "/api/ish/admin/" {
			want = 302
			if w.Header().Get("Location") != "/console/harness" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("legacy page did not hand over to Console: %v", w.Header())
			}
		}
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d", path, w.Code, want)
		}
	}
}

func TestISHLegacyEntryPreservesOnlyVisibleSpaceHint(t *testing.T) {
	sc := &svc.ServiceContext{Config: config.Config{ISHAdmin: config.ISHAdminConf{Enabled: true}}}
	var landing http.HandlerFunc
	for _, route := range ishAdminRoutes(sc) {
		if route.Path == "/api/ish/admin/" {
			landing = route.Handler
		}
	}
	const space = "17c767e4-b8a7-4aab-ae92-8c013cab560b"
	for _, tc := range []struct {
		query  string
		status int
		target string
	}{
		{"", 302, "/console/harness"},
		{"?spaceId=" + space, 302, "/console/harness?spaceId=" + space},
		{"?redirect=https://other.example", 404, ""},
		{"?spaceId=" + space + "&spaceId=" + space, 404, ""},
		{"?spaceId=not-a-space", 404, ""},
		{"?spaceId=" + space + "&token=must-not-forward", 404, ""},
	} {
		w := httptest.NewRecorder()
		landing(w, httptest.NewRequest("GET", "https://codrive-test.example/api/ish/admin/"+tc.query, nil))
		if w.Code != tc.status || w.Header().Get("Location") != tc.target {
			t.Fatalf("query=%s status=%d location=%s", tc.query, w.Code, w.Header().Get("Location"))
		}
	}
}
