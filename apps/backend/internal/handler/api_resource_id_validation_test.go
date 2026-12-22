package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestResourceHandlersRejectInvalidUUIDsBeforeStorage(t *testing.T) {
	tests := []struct {
		name        string
		handler     http.HandlerFunc
		method      string
		path        string
		pathVars    map[string]string
		body        []byte
		wantMessage string
	}{
		{
			name: "work item patch", handler: PatchWorkItemHandler(nil), method: http.MethodPatch,
			path: "/api/work-items/not-a-uuid", pathVars: map[string]string{"id": "not-a-uuid"}, body: []byte(`{}`), wantMessage: "invalid work item id",
		},
		{
			name: "mission get", handler: GetMissionHandler(nil), method: http.MethodGet,
			path: "/api/missions/not-a-uuid", pathVars: map[string]string{"id": "not-a-uuid"}, wantMessage: "invalid mission id",
		},
		{
			name: "requirement get", handler: GetLifecycleRequirementHandler(nil), method: http.MethodGet,
			path: "/api/requirements/not-a-uuid", pathVars: map[string]string{"id": "not-a-uuid"}, wantMessage: "invalid requirement id",
		},
		{
			name: "mention read invalid", handler: MarkWorkbenchMentionReadHandler(nil), method: http.MethodPost,
			path: "/api/workbench/mentions/not-a-uuid/read", pathVars: map[string]string{"commentId": "not-a-uuid"}, wantMessage: "invalid comment id",
		},
		{
			name: "mention read nil uuid", handler: MarkWorkbenchMentionReadHandler(nil), method: http.MethodPost,
			path: "/api/workbench/mentions/00000000-0000-0000-0000-000000000000/read", pathVars: map[string]string{"commentId": "00000000-0000-0000-0000-000000000000"}, wantMessage: "invalid comment id",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.path, bytes.NewReader(test.body))
			request = pathvar.WithVars(request, test.pathVars)
			recorder := httptest.NewRecorder()

			test.handler(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
			}
			var response struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if response.Message != test.wantMessage {
				t.Fatalf("message=%q, want %q", response.Message, test.wantMessage)
			}
			if strings.Contains(strings.ToLower(recorder.Body.String()), "sqlstate") || strings.Contains(strings.ToLower(recorder.Body.String()), "invalid input syntax") {
				t.Fatalf("response leaked database details: %s", recorder.Body.String())
			}
		})
	}
}

func TestWriteLifecycleInternalErrorHidesStorageDetails(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/requirements/11111111-1111-4111-8111-111111111111", nil)
	recorder := httptest.NewRecorder()

	writeLifecycleInternalError(request, recorder, errors.New(`invalid input syntax for type uuid (SQLSTATE 22P02)`))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want %d", recorder.Code, http.StatusInternalServerError)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "internal server error") {
		t.Fatalf("body=%s, want generic error", body)
	}
	if strings.Contains(strings.ToLower(body), "sqlstate") || strings.Contains(strings.ToLower(body), "invalid input syntax") {
		t.Fatalf("response leaked database details: %s", body)
	}
}

func TestWriteWorkItemMutationErrorReturnsConflictWhenRequirementCompleted(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/api/work-items/11111111-1111-4111-8111-111111111111", nil)
	recorder := httptest.NewRecorder()

	writeWorkItemMutationError(request, recorder, logic.ErrWorkItemRequirementCompleted)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
	var response struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Message != logic.ErrWorkItemRequirementCompleted.Error() {
		t.Fatalf("message=%q, want %q", response.Message, logic.ErrWorkItemRequirementCompleted.Error())
	}
}

func TestWriteWorkItemMutationErrorReturnsConflictWhenAcceptanceReportIsMissing(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/api/work-items/11111111-1111-4111-8111-111111111111", nil)
	recorder := httptest.NewRecorder()

	writeWorkItemMutationError(request, recorder, logic.ErrAcceptanceReportRequiredForCompletion)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
	var response struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Message != "当前验收节点缺失验收报告" {
		t.Fatalf("message=%q", response.Message)
	}
}

func TestWriteWorkItemMutationErrorReturnsConflictWhenRequirementTerminated(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/api/work-items/11111111-1111-4111-8111-111111111111", nil)
	recorder := httptest.NewRecorder()

	writeWorkItemMutationError(request, recorder, logic.ErrRequirementTerminated)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
}

func TestWriteLifecycleErrorReturnsConflictWhenRequirementFrozen(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/api/requirements/req-1", nil)
	completed := httptest.NewRecorder()
	writeLifecycleError(request, completed, http.StatusBadRequest, logic.ErrRequirementCompleted.Error())
	if completed.Code != http.StatusConflict {
		t.Fatalf("completed status=%d, want %d: %s", completed.Code, http.StatusConflict, completed.Body.String())
	}

	terminated := httptest.NewRecorder()
	writeLifecycleError(request, terminated, http.StatusInternalServerError, logic.ErrRequirementTerminated.Error())
	if terminated.Code != http.StatusConflict {
		t.Fatalf("terminated status=%d, want %d: %s", terminated.Code, http.StatusConflict, terminated.Body.String())
	}
}

func TestWriteWorkItemMutationErrorReturnsBadRequestWhenTitleTooLong(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/api/work-items/11111111-1111-4111-8111-111111111111", nil)
	recorder := httptest.NewRecorder()

	writeWorkItemMutationError(request, recorder, logic.ErrWorkItemTitleTooLong)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	var response struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Message != logic.ErrWorkItemTitleTooLong.Error() {
		t.Fatalf("message=%q, want %q", response.Message, logic.ErrWorkItemTitleTooLong.Error())
	}
}

func TestWriteWorkItemMutationErrorHidesUnknownFailures(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/api/work-items/11111111-1111-4111-8111-111111111111", nil)
	recorder := httptest.NewRecorder()

	writeWorkItemMutationError(request, recorder, errors.New("sql: connection refused"))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want %d", recorder.Code, http.StatusInternalServerError)
	}
	if !strings.Contains(recorder.Body.String(), "internal server error") {
		t.Fatalf("body=%s, want generic error", recorder.Body.String())
	}
	if strings.Contains(strings.ToLower(recorder.Body.String()), "sql:") {
		t.Fatalf("response leaked storage details: %s", recorder.Body.String())
	}
}

func TestWriteWorkbenchMentionReadErrorReturnsNotFound(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/workbench/mentions/22222222-2222-4222-8222-222222222222/read", nil)
	recorder := httptest.NewRecorder()

	writeWorkbenchMentionReadError(request, recorder, repo.ErrWorkbenchMentionNotFound)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want %d", recorder.Code, http.StatusNotFound)
	}
	if !strings.Contains(recorder.Body.String(), "mention not found") {
		t.Fatalf("body=%s, want mention not found", recorder.Body.String())
	}
}

func TestWriteWorkItemWorkflowMutationErrorReturnsConflict(t *testing.T) {
	for _, err := range []error{logic.ErrWorkItemWorkflowCompletion, logic.ErrWorkItemWorkflowReopen} {
		t.Run(err.Error(), func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPatch, "/api/work-items/11111111-1111-4111-8111-111111111111", nil)
			response := httptest.NewRecorder()
			writeWorkItemMutationError(request, response, fmt.Errorf("%w", err))
			var body struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if e := json.Unmarshal(response.Body.Bytes(), &body); e != nil {
				t.Fatal(e)
			}
			if response.Code != 409 || body.Code != 409 || body.Message != err.Error() {
				t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
			}
		})
	}
}
