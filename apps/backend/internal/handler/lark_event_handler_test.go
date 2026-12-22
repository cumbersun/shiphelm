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

func TestLarkEventHandler_Challenge(t *testing.T) {
	t.Parallel()
	svcCtx := &svc.ServiceContext{Config: config.Config{
		LarkCallback:  config.LarkCallbackConf{VerificationToken: "tok"},
		LarkDocUnfurl: config.LarkDocUnfurlConf{Enabled: true},
	}}
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/lark/events", strings.NewReader(
		`{"challenge":"abc","token":"tok","type":"url_verification"}`,
	))
	rec := httptest.NewRecorder()
	LarkEventHandler(svcCtx).ServeHTTP(rec, req)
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

func TestLarkEventHandler_Disabled(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/lark/events", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	LarkEventHandler(&svc.ServiceContext{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestLarkEventsIgnoredByLocalRequestEventList(t *testing.T) {
	t.Parallel()
	ignoreList := loadLocalRequestEventIgnoreList(t)
	if requestEventRecorded(t, ignoreList, http.MethodPost, "/internal/v1/lark/events") {
		t.Fatal("cloud-doc events must be on IgnoreList so ACK is not delayed by request_events")
	}
	if !requestEventRecorded(t, ignoreList, http.MethodPost, "/internal/v1/lark/callbacks") {
		t.Fatal("chat url preview /lark/callbacks must keep request_events recording")
	}
}
