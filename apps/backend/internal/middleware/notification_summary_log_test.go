package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/logx"
)

func TestNotificationSummaryLogKeepsOnlyMetadata(t *testing.T) {
	for _, tc := range []struct {
		name    string
		path    string
		verbose bool
		status  int
	}{
		{"brief_error", "/api/notifications/summary", false, http.StatusInternalServerError},
		{"verbose_error", "/api/notifications/summary", true, http.StatusInternalServerError},
		{"verbose_success", "/api/notifications/summary/", true, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			logx.SetWriter(logx.NewWriter(&output))
			defer logx.Reset()
			req := httptest.NewRequest(http.MethodGet, tc.path+"?cursor=synthetic-cursor", nil)
			req.Header.Set("Authorization", "Bearer synthetic-session")
			req.Header.Set("Cookie", "session=synthetic-cookie")
			rec := httptest.NewRecorder()
			NewAgentSafeHTTPLogMiddleware(tc.verbose)(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer synthetic-session" || r.Header.Get("Cookie") != "session=synthetic-cookie" || r.URL.Query().Get("cursor") != "synthetic-cursor" {
					t.Fatal("logging changed the request seen by the endpoint")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("synthetic-response"))
			})(rec, req)
			if rec.Code != tc.status || rec.Body.String() != "synthetic-response" {
				t.Fatal("logging changed the HTTP response")
			}
			if strings.Contains(output.String(), "synthetic-") {
				t.Fatal("notification request or response content appeared in HTTP log")
			}
			var record struct{ Route, Level, Content string }
			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal("expected one structured HTTP log record")
			}
			wantLevel := "info"
			if tc.status >= http.StatusInternalServerError {
				wantLevel = "error"
			}
			if record.Route != "/api/notifications/summary" || record.Level != wantLevel || !strings.Contains(record.Content, "method=GET status="+strconv.Itoa(tc.status)) {
				t.Fatal("incorrect route, severity, method or status in HTTP log")
			}
		})
	}
}
