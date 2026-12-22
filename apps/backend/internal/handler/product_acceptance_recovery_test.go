package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceRecoveryCapabilityRequiresLiveFlagAndSystemAdmin(t *testing.T) {
	service := &svc.ServiceContext{}
	service.Config.Mode = "prod"
	for _, tc := range []struct {
		name    string
		admin   bool
		enabled bool
		want    bool
	}{
		{"admin with both switches off", true, false, false},
		{"admin with test bench enabled", true, true, true},
		{"regular user with test bench enabled", false, true, false},
		{"admin after disabling test bench", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live := service.Config
			live.ProductAcceptanceReview.TestBenchEnabled = tc.enabled
			service.SetLiveConfig(&live)
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "11111111-1111-4111-8111-111111111111")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.admin})
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/product-acceptance-review/capabilities", nil).WithContext(ctx)
			GetAcceptanceCapabilitiesHandler(service)(w, req)
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"canRecoverRuns":true`) != tc.want {
				t.Fatalf("capabilities: got %d %s, want canRecoverRuns=%t", w.Code, w.Body.String(), tc.want)
			}
			if strings.Contains(w.Body.String(), `"canTest":true`) != tc.enabled {
				t.Fatalf("capabilities: got %s, want canTest=%t", w.Body.String(), tc.enabled)
			}
		})
	}
}

func TestAcceptanceRecoveryFormalBatchPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires marked disposable PostgreSQL database")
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
	if err := db.Raw(`SELECT current_database(), to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("disposable fixture required", name, err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := tx.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}

	service := &svc.ServiceContext{DefaultDB: tx}
	service.Config.Mode = "prod"
	user := context.WithValue(context.Background(), ctxkey.UserIDKey, uuid.NewString())
	admin := context.WithValue(user, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	call := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		w := httptest.NewRecorder()
		handler := ListRecoverableAcceptanceRunsHandler(service)
		if method == http.MethodPost {
			handler = ResumeAcceptanceRunHandler(service)
		}
		handler(w, request)
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("private response is cacheable")
		}
		return w
	}
	const list = "/api/product-acceptance-review/runs/recoverable"
	const resume = "/api/product-acceptance-review/runs/resume"
	runBody := func(id string) string { return `{"runId":"` + id + `"}` }
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	addRun := func(env, policy, state string, scheduled time.Time) string {
		t.Helper()
		run, created, err := productacceptance.NewStore(tx).EstablishRun(admin, productacceptance.EstablishRunInput{
			Environment: env, PolicyKey: policy, InitialWeekStart: "2026-11-02",
			ScheduledAt: scheduled, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","WeeklyPool":true}`), Seed: 7,
		})
		if err != nil || !created {
			t.Fatal(run, created, err)
		}
		exec("UPDATE product_acceptance_runs SET state=? WHERE id=?", state, run.ID)
		return run.ID
	}
	formal := addRun("prod", "weekly-v1", "generating", at)
	bench := addRun("prod", productacceptance.TestBenchPolicyPrefix+"qa", "generating", at)
	other := addRun("pre", "weekly-v1", "generating", at)
	busy := addRun("prod", "weekly-v1", "sampled", at.AddDate(0, 0, 7))
	exec("UPDATE product_acceptance_runs SET lease_owner='worker', lease_until=clock_timestamp()+interval '1 minute' WHERE id=?", busy)
	req, mission := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO missions(id,task_type,status) VALUES (?,'acceptance','pending')", mission)
	exec("INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')", req, formal)
	exec(`INSERT INTO product_acceptance_selections(run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,mission_id,state)
		VALUES (?,?,1,'owner','random','{}','{}',?,'created')`, formal, req, mission)

	for _, ctx := range []context.Context{context.Background(), user} {
		if w := call(ctx, http.MethodGet, list, ""); w.Code != http.StatusForbidden {
			t.Fatalf("unauthorized list: %d %s", w.Code, w.Body.String())
		}
		if w := call(ctx, http.MethodPost, resume, runBody(formal)); w.Code != http.StatusForbidden {
			t.Fatalf("unauthorized resume: %d %s", w.Code, w.Body.String())
		}
	}
	w := call(admin, http.MethodGet, list, "")
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(body, formal) || !strings.Contains(body, busy) ||
		strings.Contains(body, bench) || strings.Contains(body, other) || strings.Contains(body, "configSnapshot") {
		t.Fatalf("unscoped list: %d %s", w.Code, body)
	}
	for _, id := range []string{bench, other} {
		if w := call(admin, http.MethodPost, resume, runBody(id)); w.Code != http.StatusNotFound {
			t.Fatalf("out-of-scope resume: %d %s", w.Code, w.Body.String())
		}
	}
	if w := call(admin, http.MethodPost, resume, runBody(busy)); w.Code != http.StatusConflict {
		t.Fatalf("leased resume: %d %s", w.Code, w.Body.String())
	}
	for i := 0; i < 2; i++ {
		if w := call(admin, http.MethodPost, resume, runBody(formal)); w.Code != http.StatusOK ||
			!strings.Contains(w.Body.String(), `"state":"completed"`) || !strings.Contains(w.Body.String(), `"created":0`) {
			t.Fatalf("resume %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if w := call(admin, http.MethodGet, list, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), formal) {
		t.Fatalf("completed batch still listed: %d %s", w.Code, w.Body.String())
	}
	var preserved int64
	if err := tx.Table("product_acceptance_selections").Where("run_id=? AND requirement_id=? AND mission_id=?", formal, req, mission).Count(&preserved).Error; err != nil || preserved != 1 {
		t.Fatal("original selection or Mission lost", preserved, err)
	}
	var run productacceptance.Run
	if err := tx.First(&run, "id=?", formal).Error; err != nil || run.LeaseOwner != nil || run.LeaseUntil != nil || run.FencingToken != 1 {
		t.Fatal("resume did not release its lease or advanced a completed run", run, err)
	}
}
