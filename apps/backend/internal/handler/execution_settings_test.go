package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExecutionHTTPSettingsGuards(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
		locked           bool
		active           int
	}{
		{"locked provider", `{"provider":"claude"}`, "provider_locked", true, 0},
		{"active model", `{"model":"different"}`, "run_active", false, 1},
		{"active workspace", `{"workspace_ref":"other"}`, "run_active", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectBegin()
			var locked any
			if tc.locked {
				locked = time.Now()
			}
			mock.ExpectQuery(`SELECT .*local_conversations.*user_id.*FOR UPDATE`).WithArgs("conversation", "owner", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "provider", "provider_locked_at", "status"}).AddRow("conversation", "owner", "codex", locked, "active"))
			if !tc.locked {
				mock.ExpectQuery(`SELECT count\(\*\).*local_conversation_runs`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tc.active))
			}
			mock.ExpectRollback()
			req := httptest.NewRequest("PATCH", "/", strings.NewReader(tc.body))
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
			req = pathvar.WithVars(req, map[string]string{"conversation_id": "conversation"})
			rec := httptest.NewRecorder()
			NewExecutionHandler(localconversation.NewRepository(db)).PatchConversation(rec, req)
			if rec.Code != 409 || !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
