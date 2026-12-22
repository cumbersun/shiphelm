package browserws

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTitleEndpointChecksOriginAndInput(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	h.GenerateTitle = func(context.Context, string) (string, error) { return "新增 Git 信息栏", nil }
	for _, tc := range []struct {
		method, origin, body string
		code                 int
	}{
		{"POST", "http://localhost:5173", `{"content":"增加 Git 信息"}`, 200},
		{"POST", "https://other.test", `{"content":"增加 Git 信息"}`, 403},
		{"GET", "http://localhost:5173", `{}`, 405},
		{"POST", "http://localhost:5173", `{"content":""}`, 400},
	} {
		r := httptest.NewRequest(tc.method, "http://localhost/api/execution/v1/conversation-title", strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}
