package logic

import (
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestErrIfRequirementNotMutable(t *testing.T) {
	// ACTIVE/PENDING 可改；DONE、TERMINATED 分别对应完成/终止错误。
	tests := []struct {
		status string
		want   error
	}{
		{status: "ACTIVE", want: nil},
		{status: "PENDING", want: nil},
		{status: "COMPLETED", want: nil},
		{status: "DONE", want: ErrRequirementCompleted},
		{status: "done", want: ErrRequirementCompleted},
		{status: "TERMINATED", want: ErrRequirementTerminated},
		{status: "terminated", want: ErrRequirementTerminated},
		{status: " DONE ", want: ErrRequirementCompleted},
	}
	for _, test := range tests {
		got := errIfRequirementNotMutable(test.status)
		if !errors.Is(got, test.want) {
			t.Fatalf("status=%q got=%v want=%v", test.status, got, test.want)
		}
	}
}

func TestEnsureRequirementModifiableRowRejectsFrozenEvenForAdmin(t *testing.T) {
	ctx := ctxWithUserAndPermission("admin-1", map[string]interface{}{"is_system_admin": true})
	logic := NewLifecycleAPILogic(ctx, &svc.ServiceContext{})

	if err := logic.ensureRequirementModifiableRow("req-1", &model.Requirements{Status: "DONE"}); !errors.Is(err, ErrRequirementCompleted) {
		t.Fatalf("DONE admin err=%v, want ErrRequirementCompleted", err)
	}
	if err := logic.ensureRequirementModifiableRow("req-1", &model.Requirements{Status: "TERMINATED"}); !errors.Is(err, ErrRequirementTerminated) {
		t.Fatalf("TERMINATED admin err=%v, want ErrRequirementTerminated", err)
	}
	if err := logic.ensureRequirementModifiableRow("req-1", &model.Requirements{Status: "ACTIVE"}); err != nil {
		t.Fatalf("ACTIVE admin err=%v, want nil", err)
	}
}

func TestClassifyAgentMCPErrorMapsRequirementFrozenToConflict(t *testing.T) {
	if got := ClassifyAgentMCPError(ErrRequirementCompleted); got.Status != 409 || got.Code != "BUSINESS_RULE_BLOCKED" {
		t.Fatalf("completed classification=%+v", got)
	}
	if got := ClassifyAgentMCPError(ErrRequirementTerminated); got.Status != 409 || got.Code != "BUSINESS_RULE_BLOCKED" {
		t.Fatalf("terminated classification=%+v", got)
	}
}
