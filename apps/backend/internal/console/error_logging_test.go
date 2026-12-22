package console

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/logx"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestConsoleFailureLogsCauseAndResponseRID(t *testing.T) {
	for _, tc := range []struct {
		name          string
		databaseError bool
		status        int
	}{
		{"database failure", true, 500}, {"missing membership", false, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			old := logx.Reset()
			logx.SetWriter(logx.NewWriter(&output))
			defer logx.SetWriter(old)
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			if err != nil {
				t.Fatal(err)
			}
			const cause = "permission denied for table console_members (SQLSTATE 42501)"
			query := mock.ExpectQuery(`SELECT .*console_members`).WithArgs("test-user", 1)
			if tc.databaseError {
				query.WillReturnError(errors.New(cause))
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"role", "status"}))
			}
			r := httptest.NewRequest("GET", "/api/console/me?secret=private-query", nil)
			r.Header.Set("Cookie", "private-cookie")
			r.Header.Set("Authorization", "private-bearer")
			r.Header.Set("Auth-Token", "private-auth-token")
			tid, _ := trace.TraceIDFromHex("4b52814292807ddc8777acc6fb65f881")
			sid, _ := trace.SpanIDFromHex("4ab629eed2c2d821")
			ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
			r = r.WithContext(context.WithValue(ctx, ctxkey.UserIDKey, "test-user"))
			w := httptest.NewRecorder()
			(&Store{DB: gdb}).Handler("me")(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			var body struct {
				RID string `json:"rid"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tc.databaseError {
				for _, want := range []string{"[console] request failed", "operation=me", "stage=authorize", cause, body.RID} {
					if want == "" || !strings.Contains(output.String(), want) {
						t.Errorf("missing %q in %s", want, output.String())
					}
				}
				if strings.Contains(w.Body.String(), cause) {
					t.Fatal("database cause exposed to client")
				}
			} else if strings.Contains(output.String(), "[console] request failed") {
				t.Fatal("expected denial logged as server failure")
			}
			for _, secret := range []string{"private-query", "private-cookie", "private-bearer", "private-auth-token"} {
				if strings.Contains(output.String(), secret) {
					t.Fatalf("logged credential %s", secret)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
