package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestTerminateAndCreateHandlerRejects501ChineseCharacters(t *testing.T) {
	body, err := json.Marshal(map[string]string{
		"terminateReason": strings.Repeat("终", 501),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(
		http.MethodPut,
		"/api/requirements/11111111-1111-4111-8111-111111111111/terminate-and-create",
		bytes.NewReader(body),
	)
	request = pathvar.WithVars(request, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
	recorder := httptest.NewRecorder()

	TerminateAndCreateRequirementHandler(nil)(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want %d body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	var response struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if decodeErr := json.Unmarshal(recorder.Body.Bytes(), &response); decodeErr != nil {
		t.Fatalf("decode response: %v body=%s", decodeErr, recorder.Body.String())
	}
	if response.Code != "TERMINATE_REASON_REQUIRED" || response.Message != "terminate_reason_required" {
		t.Fatalf("response=%+v body=%s", response, recorder.Body.String())
	}
}
