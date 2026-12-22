package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestAcceptanceTestBenchHTTPRespectsLiveFlag(t *testing.T) {
	s := &svc.ServiceContext{}
	s.Config.Mode = "prod"
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "11111111-1111-4111-8111-111111111111")
	call := func(handler http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	assertAccess := func(t *testing.T, enabled bool) {
		t.Helper()
		getStatus, postStatus := http.StatusForbidden, http.StatusForbidden
		if enabled {
			getStatus, postStatus = http.StatusOK, http.StatusBadRequest
		}
		reads := GetAcceptanceTestBenchHandler(s)
		if w := call(reads, http.MethodGet, "/api/product-acceptance-review/testbench?kind=settings", ""); w.Code != getStatus || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("settings: got %d, want %d: %s", w.Code, getStatus, w.Body.String())
		}
		if !enabled {
			if w := call(reads, http.MethodGet, "/api/product-acceptance-review/testbench?kind=runs", ""); w.Code != http.StatusForbidden {
				t.Errorf("runs: got %d, want 403: %s", w.Code, w.Body.String())
			}
		}
		if w := call(RunAcceptanceTestBenchHandler(s), http.MethodPost, "/api/product-acceptance-review/testbench/actions", `{`); w.Code != postStatus {
			t.Errorf("actions: got %d, want %d: %s", w.Code, postStatus, w.Body.String())
		}
		w := call(GetAcceptanceCapabilitiesHandler(s), http.MethodGet, "/api/product-acceptance-review/capabilities", "")
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"canTest":true`) != enabled {
			t.Errorf("capabilities: got %d %s, want canTest=%t", w.Code, w.Body.String(), enabled)
		}
	}
	t.Run("omitted", func(t *testing.T) { assertAccess(t, false) })
	on := s.Config
	on.ProductAcceptanceReview.TestBenchEnabled = true
	s.SetLiveConfig(&on)
	t.Run("hot enabled", func(t *testing.T) { assertAccess(t, true) })
	off := on
	off.ProductAcceptanceReview.TestBenchEnabled = false
	s.SetLiveConfig(&off)
	t.Run("hot disabled", func(t *testing.T) { assertAccess(t, false) })
}

func TestAcceptanceTestBenchLocalDevelopmentEntry(t *testing.T) {
	s := &svc.ServiceContext{}
	s.Config.Mode = "dev"
	s.Config.ProductAcceptanceReview.TestBenchEnabled = true
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "11111111-1111-4111-8111-111111111111")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	r := httptest.NewRequest("GET", "/api/product-acceptance-review/testbench?kind=settings", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	GetAcceptanceTestBenchHandler(s)(w, r)
	if w.Code != 200 {
		t.Fatalf("explicit local test entry closed: %d %s", w.Code, w.Body.String())
	}
}

func TestAcceptanceTestBenchClearHTTPBoundary(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		admin bool
		want  int
	}{
		{"test", true, http.StatusBadRequest},
		{"test", false, http.StatusBadRequest},
		{"dev", true, http.StatusForbidden},
		{"prod", true, http.StatusForbidden},
		{"pre", false, http.StatusForbidden},
		{"prod", false, http.StatusForbidden},
	} {
		// These cases must reject before any database operation.
		s := &svc.ServiceContext{DefaultDB: &gorm.DB{}}
		s.Config.Mode = tc.mode
		s.Config.ProductAcceptanceReview.TestBenchEnabled = true
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "11111111-1111-4111-8111-111111111111")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.admin})
		r := httptest.NewRequest(http.MethodPost, "/api/product-acceptance-review/testbench/actions", strings.NewReader(`{"action":"clear","runId":"invalid"}`)).WithContext(ctx)
		w := httptest.NewRecorder()
		RunAcceptanceTestBenchHandler(s)(w, r)
		if w.Code != tc.want {
			t.Errorf("%s admin=%t: got %d, want %d", tc.mode, tc.admin, w.Code, tc.want)
		}
	}
}

func TestAcceptanceTestBenchStillRequiresLogin(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		s := &svc.ServiceContext{}
		s.Config.ProductAcceptanceReview.TestBenchEnabled = true
		r := httptest.NewRequest(method, "/api/product-acceptance-review/testbench?kind=settings", strings.NewReader(`{"action":"refresh"}`))
		w := httptest.NewRecorder()
		AcceptanceTestBenchHandler(s)(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("anonymous %s: %d %s", method, w.Code, w.Body.String())
		}
	}
}
