package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAugmentAgentAuditContext(t *testing.T) {
	reqBody := []byte(`{"arguments":{"requirement_id":"req-1","patch":{"description":"must-not-leak"}},"mcp_context":{"action_id":"act_1720000000000_00000000-0000-4000-8000-000000000001","source_app":"agent-mcp","mcp_client_id":"agent-orchestrator","mcp_tool":"codrive.requirement.update"}}`)
	respBody := []byte(`{"code":200,"message":"success","data":{"status":"succeeded","result":{"id":"req-1"},"result_ref":"/api/agent/actions/act_1720000000000_00000000-0000-4000-8000-000000000001/result","change_records":[{"field":"priority","before":"P2","after":"P1"}]}}`)

	got := augmentAgentAuditContext(map[string]any{"resource_id": "req-1"}, reqBody, respBody, http.StatusOK)
	if got["actionId"] != "act_1720000000000_00000000-0000-4000-8000-000000000001" || got["executionStatus"] != "succeeded" || got["via"] != "agent" {
		t.Fatalf("got=%v", got)
	}
	if got["sourceApp"] != "agent-mcp" || got["mcpTool"] != "codrive.requirement.update" {
		t.Fatalf("metadata=%v", got)
	}
	raw := []byte(toJSON(got))
	if bytes.Contains(raw, []byte("must-not-leak")) {
		t.Fatalf("leaked business arguments: %s", raw)
	}
}

func TestAugmentAgentAuditContextCapturesSafeFailure(t *testing.T) {
	reqBody := []byte(`{"arguments":{"requirement_id":"req-1","patch":{"description":"secret"}},"mcp_context":{"action_id":"act_1720000000000_00000000-0000-4000-8000-000000000001","source_app":"agent-mcp","mcp_client_id":"client","mcp_tool":"codrive.requirement.update"}}`)
	respBody := []byte(`{"code":"OBJECT_VERSION_CONFLICT","message":"version changed","data":null}`)
	got := augmentAgentAuditContext(map[string]any{"resource_id": "req-1"}, reqBody, respBody, http.StatusConflict)
	if got["executionStatus"] != "failed" || got["via"] != "agent" {
		t.Fatalf("got=%v", got)
	}
	errorData, ok := got["error"].(map[string]any)
	if !ok || errorData["code"] != "OBJECT_VERSION_CONFLICT" || errorData["message"] != "version changed" {
		t.Fatalf("error=%v", got["error"])
	}
	if bytes.Contains([]byte(toJSON(got)), []byte("secret")) {
		t.Fatalf("leaked secret: %v", got)
	}
}

func TestExtractFromPathSupportsAgentAndOuterRequirementRoutes(t *testing.T) {
	for _, path := range []string{"/api/requirements/req-1", "/api/agent/requirements/req-1"} {
		req := httptest.NewRequest(http.MethodPatch, path, nil)
		got, ok := extractFromPath(req, "id")
		if !ok || got != "req-1" {
			t.Fatalf("path=%s got=%v ok=%v", path, got, ok)
		}
	}
}

func toJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}
