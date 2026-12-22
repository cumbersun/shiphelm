package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestAcceptanceAgentActRejectsInvalidArguments(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
	l := NewAgentMCPLogic(ctx, &svc.ServiceContext{})
	for _, body := range []string{`{}`, `{"mission_id":"x","action":"delete"}`, `{"mission_id":"11111111-1111-4111-8111-111111111111","action":"save_result","expected_mission_version":1,"expected_result_version":0,"result":"bogus"}`, `{"mission_id":"11111111-1111-4111-8111-111111111111","action":"start","expected_mission_version":1,"expected_result_version":0,"canManage":true}`} {
		req := &types.AgentWriteRequest{Arguments: json.RawMessage(body)}
		if _, err := l.ActOnMission("11111111-1111-4111-8111-111111111111", req); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("invalid arguments reached write: %s %v", body, err)
		}
	}
}
func TestAcceptanceAgentErrorsKeepDomainMeaning(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		code   string
	}{
		{productacceptance.ErrConflict, 409, "OBJECT_VERSION_CONFLICT"},
		{errors.Join(productacceptance.ErrForbidden, ErrAgentAuditWrite), 500, "AUDIT_WRITE_FAILED"},
		{productacceptance.ErrForbidden, 403, "PERMISSION_DENIED"},
		{ErrMissionPermissionDenied, 403, "PERMISSION_DENIED"},
		{productacceptance.ErrInvalidState, 422, "ACCEPTANCE_STATE_INVALID"},
		{productacceptance.ErrMissingResultConfirmation, 422, "ACCEPTANCE_RESULT_CONFIRMATION_REQUIRED"},
	} {
		got := ClassifyAgentMCPError(tt.err)
		if got.Status != tt.status || got.Code != tt.code {
			t.Fatalf("%v => %+v", tt.err, got)
		}
	}
}
func TestAcceptanceAgentSkipsGenericAuditReplay(t *testing.T) {
	l := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	// The operation must reach domain authorization even when a previous generic
	// audit receipt exists; do not require an actor or audit DB for this decision.
	if result, err := l.replayAgentActionByIdempotencyKey("same-input", "AGENT_MISSION_RESULT"); result != nil || err != nil {
		t.Fatalf("generic audit replay used: %+v %v", result, err)
	}
}

func TestAcceptanceAgentActNeedsNoTaskVersion(t *testing.T) {
	for _, raw := range []string{
		`{"mission_id":"11111111-1111-4111-8111-111111111111","action":"start","expected_result_version":0}`,
		`{"mission_id":"11111111-1111-4111-8111-111111111111","action":"save_result","result":"passed","expected_result_version":0}`,
		`{"mission_id":"11111111-1111-4111-8111-111111111111","action":"start","expected_result_version":0,"expected_mission_version":-9}`,
	} {
		if _, err := decodeAgentMissionAct(json.RawMessage(raw)); err != nil {
			t.Fatal("task version must not be required or validated", err)
		}
	}
}

func TestAgentMissionExemptionRequiresExplanation(t *testing.T) {
	for _, body := range []string{
		`{"mission_id":"11111111-1111-4111-8111-111111111111","action":"save_result","result":"not_required","expected_result_version":0}`,
		`{"mission_id":"11111111-1111-4111-8111-111111111111","action":"save_result","result":"not_required","explanation":"   ","expected_result_version":0}`,
	} {
		if _, err := decodeAgentMissionAct(json.RawMessage(body)); err == nil {
			t.Fatal("blank explanation accepted")
		}
	}
	input, err := decodeAgentMissionAct(json.RawMessage(`{"mission_id":"11111111-1111-4111-8111-111111111111","action":"save_result","result":"not_required","explanation":"无需方案","expected_result_version":0}`))
	if err != nil || input.Explanation != "无需方案" {
		t.Fatalf("explanation lost: %+v %v", input, err)
	}
}
