package handler

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/logic"
	"net/http/httptest"
	"testing"
)

func TestWorkflowExecutionBusinessErrorResponse(t *testing.T) {
	for _, cause := range []error{logic.ErrWorkItemWorkflowReopen, logic.ErrWorkItemWorkflowCompletion, logic.ErrWorkItemMutationConflict, logic.ErrAcceptanceReportRequiredForCompletion, logic.ErrWorkItemRequirementCompleted} {
		t.Run(cause.Error(), func(t *testing.T) {
			response := httptest.NewRecorder()
			writeWorkflowActionError(httptest.NewRequest("POST", "/", nil), response, fmt.Errorf("wrapped: %w", cause), "manual-complete", "task", "")
			var body struct {
				Message string `json:"message"`
				Data    struct {
					Code string `json:"error_code"`
				} `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != 409 || body.Message != cause.Error() || body.Data.Code == "INTERNAL_ERROR" {
				t.Fatalf("%d %s", response.Code, response.Body.String())
			}
		})
	}
	response := httptest.NewRecorder()
	writeWorkflowActionError(httptest.NewRequest("POST", "/", nil), response, fmt.Errorf("database password must not leak"), "manual-complete", "task", "")
	if response.Code != 500 || response.Body.String() == "" {
		t.Fatal(response.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(response.Body.Bytes(), &body)
	if body["message"] != "Workflow 操作失败，请稍后重试" {
		t.Fatal(body)
	}
}
