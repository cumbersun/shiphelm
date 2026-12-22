package lifecyclehttp

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/tracing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

const databaseErrorMessage = "internal server error"

type contractResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
	RID     string `json:"rid"`
}

// contractStringCodeResponse uses a string business code (e.g. USER_NOT_FOUND) instead of HTTP status.
type contractStringCodeResponse struct {
	Code    string `json:"code"`
	ErrMsg  string `json:"errMsg,omitempty"`
	Message string `json:"message"`
	Data    any    `json:"data"`
	RID     string `json:"rid"`
}

// WriteError writes the outer lifecycle JSON envelope (code = HTTP status).
func WriteError(w http.ResponseWriter, r *http.Request, status int, message string) {
	WriteErrorWithData(w, r, status, message, nil)
}

// WriteErrorWithData writes an error envelope that may still carry payload (e.g. conflict warnings).
func WriteErrorWithData(w http.ResponseWriter, r *http.Request, status int, message string, data any) {
	if messageContainsSQLState(message) {
		logDatabaseError(r, message)
		status = http.StatusInternalServerError
		message = databaseErrorMessage
	}
	rid := ridFromRequest(r)
	writeEnvelope(w, r, status, contractResponse{
		Code:    status,
		Message: message,
		Data:    data,
		RID:     rid,
	}, rid)
}

// WriteErrorCause writes an error that may still be a database driver error.
// Handlers that already flattened the error to text stay on WriteError, which only
// falls back to the SQLSTATE marker.
func WriteErrorCause(w http.ResponseWriter, r *http.Request, status int, err error) {
	if IsDatabaseError(err) {
		logDatabaseError(r, err)
		WriteError(w, r, http.StatusInternalServerError, databaseErrorMessage)
		return
	}
	message := ""
	if err != nil {
		message = err.Error()
	}
	WriteError(w, r, status, message)
}

// IsDatabaseError reports errors produced by PostgreSQL through GORM or its driver.
// GORM only translates 23505, 23503 and 42703, and only when TranslateError is enabled.
// This service does not enable it, so invalid input such as SQLSTATE 22P02 stays a
// *pgconn.PgError. Record-not-found is not a driver failure.
func IsDatabaseError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) ||
		errors.Is(err, gorm.ErrForeignKeyViolated) ||
		errors.Is(err, gorm.ErrInvalidField) ||
		errors.Is(err, gorm.ErrCheckConstraintViolated) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return true
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return true
	}
	return messageContainsSQLState(err.Error())
}

func messageContainsSQLState(message string) bool {
	return strings.Contains(strings.ToUpper(message), "SQLSTATE")
}

func logDatabaseError(r *http.Request, detail any) {
	if r == nil {
		logx.Errorf("database error hidden from client: %v", detail)
		return
	}
	logx.WithContext(r.Context()).Errorf("database error hidden from client: %v", detail)
}

// WriteErrorWithStringCode writes JSON with string code (HTTP status may differ from code field).
func WriteErrorWithStringCode(w http.ResponseWriter, r *http.Request, httpStatus int, code, message string) {
	WriteErrorWithStringCodeDetail(w, r, httpStatus, code, message, "")
}

// WriteErrorWithStringCodeDetail adds optional diagnostic text without changing the user message.
func WriteErrorWithStringCodeDetail(w http.ResponseWriter, r *http.Request, httpStatus int, code, message, detail string) {
	rid := ridFromRequest(r)
	writeEnvelope(w, r, httpStatus, contractStringCodeResponse{
		ErrMsg:  detail,
		Code:    code,
		Message: message,
		Data:    nil,
		RID:     rid,
	}, rid)
}

// WriteErrorWithStringCodeData writes JSON with string code plus a structured data payload
// (用例域 §19-13 错误信封：hint / valid_values / current_state 等随 data 下发)。
func WriteErrorWithStringCodeData(w http.ResponseWriter, r *http.Request, httpStatus int, code, message string, data any) {
	httpx.WriteJsonCtx(r.Context(), w, httpStatus, contractStringCodeResponse{
		Code:    code,
		Message: message,
		Data:    data,
		RID:     ridFromRequest(r),
	})
}

// WriteUnauthorizedUserNotFound is 401 with code USER_NOT_FOUND for deleted or missing platform user rows.
func WriteUnauthorizedUserNotFound(w http.ResponseWriter, r *http.Request) {
	WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "USER_NOT_FOUND", "用户不存在，请重新登录")
}

// WriteSuccess writes the outer lifecycle success envelope.
func WriteSuccess(w http.ResponseWriter, r *http.Request, status int, data any) {
	rid := ridFromRequest(r)
	writeEnvelope(w, r, status, contractResponse{
		Code:    status,
		Message: "success",
		Data:    data,
		RID:     rid,
	}, rid)
}

// writeEnvelope 把 rid 同时放进响应体和 X-Request-Id。头必须在写 body 之前设，
// 否则 WriteHeader 已经发出，后面再改头不会出现在响应里。
func writeEnvelope(w http.ResponseWriter, r *http.Request, status int, body any, rid string) {
	if rid != "" {
		w.Header().Set(tracing.RequestIDHeader, rid)
	}
	httpx.WriteJsonCtx(r.Context(), w, status, body)
}

// WriteJSON 原样写出 body，并在响应头带回 X-Request-Id。
// /api/query/search 这类接口不能套 code/message/data/rid 信封，否则前端解析会失败。
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	if rid := ridFromRequest(r); rid != "" {
		w.Header().Set(tracing.RequestIDHeader, rid)
	}
	httpx.WriteJsonCtx(r.Context(), w, status, body)
}

func ridFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	spanCtx := trace.SpanContextFromContext(r.Context())
	if spanCtx.IsValid() {
		return spanCtx.TraceID().String()
	}
	return strings.TrimSpace(r.Header.Get("X-Trace-ID"))
}
