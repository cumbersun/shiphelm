package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestBrowseContextV1HandlerRejectsUnknownFields(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/agent/context/v1/browse", strings.NewReader(`{
		"scope":{"object_type":"requirement","object_id":"req-1"},
		"unexpected":true
	}`))
	BrowseContextV1Handler(&svc.ServiceContext{})(recorder, request)
	assertContextV1Error(t, recorder, http.StatusBadRequest, "VALIDATION_FAILED")
}

func TestReadContextV1HandlerRejectsTargetAndCursorTogether(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/agent/context/v1/read", strings.NewReader(`{
		"target":{"object_type":"document","object_id":"document:prd"},
		"cursor":"rcur1_token"
	}`))
	ReadContextV1Handler(&svc.ServiceContext{})(recorder, request)
	assertContextV1Error(t, recorder, http.StatusBadRequest, "VALIDATION_FAILED")
}

func TestContextV1HandlersRejectOversizedBodies(t *testing.T) {
	oversized := `{"scope":{"object_type":"workspace","object_id":"current"},"padding":"` +
		strings.Repeat("x", int(contextV1RequestMaxBytes)) + `"}`
	for name, handler := range map[string]http.HandlerFunc{
		"browse": BrowseContextV1Handler(&svc.ServiceContext{}),
		"read":   ReadContextV1Handler(&svc.ServiceContext{}),
	} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/agent/context/v1/"+name, strings.NewReader(oversized))
			handler(recorder, request)
			assertContextV1Error(t, recorder, http.StatusBadRequest, "VALIDATION_FAILED")
		})
	}
}

func TestContextV1HandlersReturnEmptyCollectionForMissingOrForbiddenObject(t *testing.T) {
	for _, endpoint := range []string{"browse", "read"} {
		t.Run(endpoint, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/agent/context/v1/"+endpoint, nil)
			writeContextV1Result(
				recorder,
				request,
				nil,
				fmt.Errorf("resolve context target: %w", logic.ErrContextObjectNotFoundOrForbidden),
			)

			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			var body struct {
				Code    int               `json:"code"`
				Message string            `json:"message"`
				Data    []json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Code != http.StatusOK || body.Message != "success" || body.Data == nil || len(body.Data) != 0 {
				t.Fatalf("body=%s", recorder.Body.String())
			}
		})
	}
}

func TestContextV1HandlersKeepNonObjectErrors(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/agent/context/v1/read", nil)
	writeContextV1Result(recorder, request, nil, logic.ErrContextCursorInvalid)
	assertContextV1Error(t, recorder, http.StatusBadRequest, "CURSOR_INVALID")
}

func assertContextV1Error(t *testing.T, recorder *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if recorder.Code != status {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != code {
		t.Fatalf("code=%q body=%s", body.Code, recorder.Body.String())
	}
}
