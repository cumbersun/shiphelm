package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestV2WorkloadContractRejectsAmbiguousInputs(t *testing.T) {
	for _, r := range []AgentWorkloadRequest{{ResourceTypes: []string{"task"}}, {GroupBy: []string{"made_up"}}, {Mode: "summary", Cursor: "old"}, {Cohort: "completed_in_period"}, {Cohort: "created_in_period", From: "2026-02-30", To: "2026-03-01"}, {From: "2026-01-01"}, {Risk: "unknown"}, {ResourceTypes: []string{"mission", "mission"}}} {
		if err := normalizeAgentWorkload(&r); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	r := AgentWorkloadRequest{}
	if err := normalizeAgentWorkload(&r); err != nil || len(r.ResourceTypes) != 2 || r.Mode != "summary" || r.Limit != 10 {
		t.Fatalf("defaults %+v %v", r, err)
	}
}

func TestV2WorkloadMissingPermissionScopeFailsClosed(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "caller")
	_, err := NewAgentMCPLogic(ctx, &svc.ServiceContext{}).QueryWorkload(&AgentWorkloadRequest{})
	if !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatalf("missing permission scope: %v", err)
	}
}
