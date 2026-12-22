package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func TestWriteLifecycleCauseHidesDatabaseErrors(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/projects", nil)
	recorder := httptest.NewRecorder()

	writeLifecycleCause(request, recorder, http.StatusBadRequest, gorm.ErrDuplicatedKey)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("gorm sentinel status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "internal server error") || strings.Contains(body, "duplicated key") {
		t.Fatalf("gorm sentinel body=%s", body)
	}

	recorder = httptest.NewRecorder()
	writeLifecycleCause(request, recorder, http.StatusBadRequest, &pgconn.PgError{
		Severity: "ERROR",
		Code:     "22P02",
		Message:  `invalid input syntax for type uuid: "11"`,
	})
	body = recorder.Body.String()
	if recorder.Code != http.StatusInternalServerError || strings.Contains(body, "SQLSTATE") || strings.Contains(body, "invalid input syntax") {
		t.Fatalf("pg error status=%d body=%s", recorder.Code, body)
	}
}
