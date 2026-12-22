package console

import (
	"errors"
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"
)

// Keep internal causes in server logs; clients retain the existing safe envelope.
func writeOperationError(w http.ResponseWriter, r *http.Request, operation, stage string, err error) {
	writeError(w, r, err)
	status := http.StatusInternalServerError
	var e *Error
	if errors.As(err, &e) {
		status = e.Status
	}
	if status < http.StatusInternalServerError {
		return
	}
	// The response writer has resolved the RID using the same trace/header fallback
	// as the JSON envelope. Do not log request headers, query strings or bodies.
	logx.WithContext(r.Context()).Errorf("[console] request failed operation=%s stage=%s method=%s status=%d rid=%s error=%v",
		operation, stage, r.Method, status, w.Header().Get("X-Request-Id"), err)
}
