package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the real domain/store boundary with a user that has no roles. All
// fixtures live in a rollback transaction on a marked disposable database.
func TestAcceptanceTestBenchOrdinaryUserPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("disposable fixture required", name, err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	user := uuid.NewString()
	if err := tx.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, user).Error; err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: tx}
	service.Config.Mode = "pre"
	service.Config.ProductAcceptanceReview.TestBenchEnabled = true
	service.Config.ProductAcceptanceReview.InitialWeekStart = "2026-11-02"
	service.Config.ProductAcceptanceReview.SpaceIDs = []string{uuid.NewString()}
	service.Config.LarkNotify.BoardBaseURL = "https://codrive.test"
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": false})
	call := func(handler http.HandlerFunc, method, url, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body)).WithContext(ctx)
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	for _, kind := range []string{"settings", "runs", "candidates"} {
		w := call(GetAcceptanceTestBenchHandler(service), http.MethodGet, "/api/product-acceptance-review/testbench?kind="+kind, "")
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("ordinary %s: %d %s", kind, w.Code, w.Body.String())
		}
	}
	w := call(GetAcceptanceCapabilitiesHandler(service), http.MethodGet, "/api/product-acceptance-review/capabilities", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"canTest":true`) || !strings.Contains(w.Body.String(), `"canManage":false`) {
		t.Fatalf("capabilities %d %s", w.Code, w.Body.String())
	}
	w = call(RunAcceptanceTestBenchHandler(service), http.MethodPost, "/api/product-acceptance-review/testbench/actions", `{"action":"refresh"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"refreshed"`) {
		t.Fatalf("ordinary readiness %d %s", w.Code, w.Body.String())
	}
	// These requests reach ordinary domain validation instead of failing a role check.
	for _, body := range []string{`{"action":"establish","scenario":"ordinary","runDate":"2026-11-05"}`, `{"action":"sample","runId":"invalid"}`, `{"action":"generate","runId":"invalid"}`, `{"action":"resume","runId":"invalid"}`} {
		w = call(RunAcceptanceTestBenchHandler(service), http.MethodPost, "/api/product-acceptance-review/testbench/actions", body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("role blocked action %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	w = call(RunAcceptanceTestBenchHandler(service), http.MethodPost, "/api/product-acceptance-review/testbench/actions", `{"action":"clear"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("pre cleanup allowed: %d %s", w.Code, w.Body.String())
	}
	// Only test-bench authorization changed. No global manager/PMO role is granted.
	for _, item := range []struct {
		handler           http.HandlerFunc
		method, url, body string
	}{
		{ListAcceptanceDiagnosticsHandler(service), http.MethodGet, "/api/product-acceptance-review/diagnostics", ""},
		{CreateManualAcceptanceReviewHandler(service), http.MethodPost, "/api/product-acceptance-review/manual", `{}`},
	} {
		w = call(item.handler, item.method, item.url, item.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("formal management widened: %d %s", w.Code, w.Body.String())
		}
	}
	var roles int64
	if err := tx.Table("user_roles").Where("user_id=?", user).Count(&roles).Error; err != nil || roles != 0 {
		t.Fatal("account roles changed", roles, err)
	}
}
