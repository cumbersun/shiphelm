package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestLarkCallbackHandler_Challenge(t *testing.T) {
	t.Parallel()
	svcCtx := &svc.ServiceContext{Config: config.Config{LarkCallback: config.LarkCallbackConf{
		Enabled:           true,
		VerificationToken: "tok",
	}}}
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/lark/callbacks", strings.NewReader(
		`{"challenge":"abc","token":"tok","type":"url_verification"}`,
	))
	rec := httptest.NewRecorder()
	LarkCallbackHandler(svcCtx).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["challenge"] != "abc" {
		t.Fatalf("body %+v", body)
	}
}

func TestLarkCallbackHandler_Disabled(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/lark/callbacks", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	LarkCallbackHandler(&svc.ServiceContext{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}
