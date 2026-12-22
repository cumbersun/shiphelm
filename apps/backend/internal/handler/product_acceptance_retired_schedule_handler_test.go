package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceRetiredScheduleEndpointsReturnGoneWithoutDatabaseQueries(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: db}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "11111111-1111-4111-8111-111111111111")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	id := "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct {
		method, path, body string
		handler            http.HandlerFunc
	}{
		{http.MethodGet, "/api/product-acceptance-review/missed-schedules", "", ListMissedAcceptanceSchedulesHandler(service)},
		{http.MethodPut, "/api/product-acceptance-review/missed-schedules/" + id + "/handling", `{"reason":"旧客户端","expectedVersion":0,"idempotencyKey":"old-request"}`, ResolveMissedAcceptanceScheduleHandler(service)},
	} {
		request := pathvar.WithVars(httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)).WithContext(ctx), map[string]string{"id": id})
		response := httptest.NewRecorder()
		tc.handler(response, request)
		if response.Code != http.StatusGone || !strings.Contains(response.Body.String(), "已移除") {
			t.Fatalf("retired endpoint: %d %s", response.Code, response.Body.String())
		}
		if response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("private response cache policy lost")
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
