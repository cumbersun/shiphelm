package lifecyclehttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

func TestWriteErrorHidesDatabaseDriverMessage(t *testing.T) {
	messages := []string{
		`ERROR: invalid input syntax for type uuid: "11" (SQLSTATE 22P02)`,
		`ERROR: value too long for type character varying(128) (SQLSTATE 22001)`,
		`ERROR: relation "webhook_events" does not exist (SQLSTATE 42P01)`,
		`ERROR: duplicate key value violates unique constraint "uniq" (SQLSTATE 23505)`,
		`wrap: ERROR: invalid input syntax for type uuid: "11" (SQLSTATE 22P02)`,
	}
	for _, message := range messages {
		t.Run(message, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/projects", nil)
			recorder := httptest.NewRecorder()

			WriteError(recorder, request, http.StatusBadRequest, message)

			if recorder.Code != http.StatusInternalServerError {
				t.Fatalf("status=%d, want 500: %s", recorder.Code, recorder.Body.String())
			}
			var response struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if response.Code != http.StatusInternalServerError || response.Message != "internal server error" {
				t.Fatalf("response=%+v, want code 500 message internal server error", response)
			}
			body := recorder.Body.String()
			if strings.Contains(body, "SQLSTATE") || strings.Contains(body, "invalid input syntax") {
				t.Fatalf("response leaked database details: %s", body)
			}
		})
	}
}

func TestWriteErrorKeepsPrefixedMessageWithoutSQLState(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/projects", nil)
	recorder := httptest.NewRecorder()

	WriteError(recorder, request, http.StatusBadRequest, "ERROR: name is required")

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "ERROR: name is required") {
		t.Fatalf("body=%s", recorder.Body.String())
	}
}

func TestIsDatabaseErrorUsesDriverAndGormTypes(t *testing.T) {
	pgErr := &pgconn.PgError{Severity: "ERROR", Code: "22P02", Message: `invalid input syntax for type uuid: "11"`}
	if !IsDatabaseError(fmt.Errorf("insert project: %w", pgErr)) {
		t.Fatal("wrapped pgconn.PgError should be a database error")
	}
	pqErr := &pq.Error{Severity: "ERROR", Code: "23505", Message: "duplicate key value violates unique constraint"}
	if !IsDatabaseError(pqErr) {
		t.Fatal("pq.Error should be a database error")
	}
	if !IsDatabaseError(gorm.ErrDuplicatedKey) || !IsDatabaseError(gorm.ErrForeignKeyViolated) || !IsDatabaseError(gorm.ErrInvalidField) {
		t.Fatal("gorm constraint errors should be database errors")
	}
	if IsDatabaseError(gorm.ErrRecordNotFound) || IsDatabaseError(errors.New("name is required")) {
		t.Fatal("record not found and business errors are not database errors")
	}
}

func TestEnvelopeKeepsRIDAndEchoesItAsRequestID(t *testing.T) {
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("trace id: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	request = request.WithContext(trace.ContextWithSpanContext(request.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
	})))

	for _, write := range []struct {
		name string
		fn   func(http.ResponseWriter, *http.Request)
	}{
		{"success", func(w http.ResponseWriter, r *http.Request) {
			WriteSuccess(w, r, http.StatusOK, map[string]string{"id": "u1"})
		}},
		{"error", func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, http.StatusBadRequest, "name is required")
		}},
		{"string code", func(w http.ResponseWriter, r *http.Request) {
			WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "USER_NOT_FOUND", "用户不存在，请重新登录")
		}},
	} {
		t.Run(write.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			write.fn(recorder, request)

			var response struct {
				RID string `json:"rid"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			const want = "4bf92f3577b34da6a3ce929d0e0e4736"
			if response.RID != want {
				t.Fatalf("rid = %q, want %q", response.RID, want)
			}
			if got := recorder.Header().Values("X-Request-Id"); len(got) != 1 || got[0] != want {
				t.Fatalf("X-Request-Id = %v, want [%q]", got, want)
			}
		})
	}
}

func TestWriteJSONKeepsBodyAndSetsRequestID(t *testing.T) {
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("trace id: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/query/search", nil)
	request = request.WithContext(trace.ContextWithSpanContext(request.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
	})))
	recorder := httptest.NewRecorder()
	body := map[string]any{
		"entity":     "work_item",
		"items":      []any{},
		"dicts":      map[string]any{},
		"pagination": map[string]any{"total": 0},
	}

	WriteJSON(recorder, request, http.StatusOK, body)

	var decoded map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	for _, key := range []string{"entity", "items", "dicts", "pagination"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("body missing %s: %s", key, recorder.Body.String())
		}
	}
	if _, ok := decoded["rid"]; ok {
		t.Fatalf("body must not gain rid: %s", recorder.Body.String())
	}
	if _, ok := decoded["data"]; ok {
		t.Fatalf("body must not be wrapped: %s", recorder.Body.String())
	}
	const want = "4bf92f3577b34da6a3ce929d0e0e4736"
	if got := recorder.Header().Values("X-Request-Id"); len(got) != 1 || got[0] != want {
		t.Fatalf("X-Request-Id = %v, want [%q]", got, want)
	}
}

func TestWriteErrorKeepsBusinessMessage(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/projects", nil)
	recorder := httptest.NewRecorder()

	WriteError(recorder, request, http.StatusBadRequest, "name is required")

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Code != http.StatusBadRequest || response.Message != "name is required" {
		t.Fatalf("response=%+v", response)
	}
}
