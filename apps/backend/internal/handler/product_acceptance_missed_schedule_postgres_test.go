package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAcceptanceMissedSchedulesHTTPPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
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
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture missing")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	pmo, reader := uuid.NewString(), uuid.NewString()
	service := &svc.ServiceContext{DefaultDB: tx, Config: config.Config{ProductAcceptanceReview: config.ProductAcceptanceReviewConf{PMOUserID: pmo}}}
	service.Config.Mode = "test"
	store := productacceptance.NewStore(tx)
	scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	var ids []string
	for _, env := range []string{"test", "test", "outside"} {
		row, _, err := store.RecordMissedSchedule(context.Background(), productacceptance.MissedScheduleInput{Environment: env, PolicyKey: "weekly-v1", ScheduledAt: scheduled, DetectedAt: scheduled.Add(time.Minute), ReasonCode: "timer_late"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, row.ID)
		scheduled = scheduled.AddDate(0, 0, 7)
	}
	request := func(handler http.HandlerFunc, method, url, body, user, id string, admin bool) *httptest.ResponseRecorder {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": admin})
		r := httptest.NewRequest(method, url, strings.NewReader(body)).WithContext(ctx)
		if id != "" {
			r = pathvar.WithVars(r, map[string]string{"id": id})
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	list := ListMissedAcceptanceSchedulesHandler(service)
	resolve := ResolveMissedAcceptanceScheduleHandler(service)
	for _, handler := range []http.HandlerFunc{list, resolve} {
		w := request(handler, "PUT", "/api/product-acceptance-review/missed-schedules", "{}", reader, ids[0], false)
		if w.Code != 403 || strings.Contains(w.Body.String(), ids[0]) {
			t.Fatalf("reader access: %d %s", w.Code, w.Body.String())
		}
	}
	for _, query := range []string{"pageSize=0", "pageSize=101", "pageSize=x", "cursor=invalid", "state=all"} {
		w := request(list, "GET", "/api/product-acceptance-review/missed-schedules?"+query, "", pmo, "", false)
		if w.Code != 400 {
			t.Fatalf("invalid %s: %d %s", query, w.Code, w.Body.String())
		}
	}
	first := request(list, "GET", "/api/product-acceptance-review/missed-schedules?pageSize=1&environment=outside", "", pmo, "", false)
	var page struct {
		Data productacceptance.MissedSchedulesPage `json:"data"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || first.Code != 200 || len(page.Data.Items) != 1 || !page.Data.HasMore {
		t.Fatalf("first page %d %s", first.Code, first.Body.String())
	}
	if first.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(first.Body.String(), ids[2]) || strings.Contains(first.Body.String(), "requestFingerprint") || strings.Contains(first.Body.String(), "environment") {
		t.Fatalf("scope or private projection: %s", first.Body.String())
	}
	prior := page.Data.Items[0].ID
	second := request(list, "GET", "/api/product-acceptance-review/missed-schedules?pageSize=1&cursor="+page.Data.NextCursor, "", reader, "", true)
	if err := json.Unmarshal(second.Body.Bytes(), &page); err != nil || second.Code != 200 || len(page.Data.Items) != 1 || page.Data.HasMore || page.Data.Items[0].ID == prior {
		t.Fatalf("second page %d %s", second.Code, second.Body.String())
	}
	body := fmt.Sprintf(`{"reason":"人工处理完成，保留候选到后续批次","idempotencyKey":"http-handle","expectedVersion":0}`)
	outside := request(resolve, "PUT", "/", body, pmo, ids[2], false)
	if outside.Code != 404 {
		t.Fatalf("outside: %d %s", outside.Code, outside.Body.String())
	}
	for _, body := range []string{`{}`, `{"reason":" ","idempotencyKey":"x","expectedVersion":0}`, `{"reason":"x","idempotencyKey":"x"}`, `{"reason":"x","idempotencyKey":"x","expectedVersion":-1}`, `{"reason":"x","idempotencyKey":"x","expectedVersion":0} trailing`} {
		w := request(resolve, "PUT", "/", body, pmo, ids[0], false)
		if w.Code != 400 {
			t.Fatalf("invalid handling: %d %s", w.Code, w.Body.String())
		}
	}
	good := request(resolve, "PUT", "/", body, pmo, ids[0], false)
	if good.Code != 200 || !strings.Contains(good.Body.String(), `"state":"handled"`) || !strings.Contains(good.Body.String(), pmo) {
		t.Fatalf("handled %d %s", good.Code, good.Body.String())
	}
	repeat := request(resolve, "PUT", "/", body, pmo, ids[0], false)
	if repeat.Code != 200 || repeat.Body.String() != good.Body.String() {
		t.Fatalf("retry: %d %s", repeat.Code, repeat.Body.String())
	}
	stale := request(resolve, "PUT", "/", strings.Replace(body, "http-handle", "different-key", 1), pmo, ids[0], false)
	if stale.Code != 409 {
		t.Fatalf("stale: %d %s", stale.Code, stale.Body.String())
	}
	var count int64
	if err := tx.Table("product_acceptance_runs").Where("environment='test' AND policy_key='weekly-v1'").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("HTTP handling generated batch: %d %v", count, err)
	}
}
