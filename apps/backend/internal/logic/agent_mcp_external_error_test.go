package logic

import "testing"

func TestV4ExternalActionPreservesKnownRejectionSemantics(t *testing.T) {
	for _, code := range []string{"OBJECT_VERSION_CONFLICT", "VALIDATION_FAILED", "OBJECT_NOT_FOUND", "PERMISSION_DENIED", "BACKEND_UNAVAILABLE"} {
		t.Run(code, func(t *testing.T) {
			out := externalAgentResponse(AgentAuditMeta{ActionID: "action"}, agentExternalRecord{OperationID: "operation", Attempt: 1}, agentExternalOutcome{
				State: "failed", Result: map[string]any{"code": code},
			}, false)
			if out.OK || out.Status != "failed" || out.Error == nil || out.Error.Code != code {
				t.Fatalf("known rejection was lost: %+v", out.Error)
			}
			if out.Error.Details.(map[string]any)["retryable"] != false {
				t.Fatal("known rejection must not invite automatic retries")
			}
		})
	}
	for _, state := range []string{"unknown", "processing"} {
		out := externalAgentResponse(AgentAuditMeta{}, agentExternalRecord{}, agentExternalOutcome{State: state, Result: map[string]any{"code": "OBJECT_VERSION_CONFLICT"}}, false)
		if state == "unknown" && (out.Error == nil || out.Error.Code != "DELIVERY_STATUS_UNKNOWN") {
			t.Fatal("unknown delivery was misrepresented as a definite rejection")
		}
		if state == "processing" && (!out.OK || out.Error != nil) {
			t.Fatal("processing receipt was misrepresented as failed")
		}
	}
	out := externalAgentResponse(AgentAuditMeta{}, agentExternalRecord{}, agentExternalOutcome{State: "failed", Result: map[string]any{"code": "UNTRUSTED_UPSTREAM_CODE"}}, false)
	if out.Error == nil || out.Error.Code != "BUSINESS_RULE_BLOCKED" {
		t.Fatal("unrecognized rejection must retain the stable fallback")
	}
}
