package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestFeedbackRequirementCreateCannotBypassLinkGuardThroughLogic(t *testing.T) {
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{})
	if _, err := l.CreateRequirement(&types.LifecycleCreateRequirementRequest{FeedbackID: "feedback-a"}); !errors.Is(err, ErrFeedbackRequirementOperationRequired) {
		t.Fatal(err)
	}
	if _, err := l.CreateRequirement(&types.LifecycleCreateRequirementRequest{Title: "普通需求"}); err == nil || err.Error() != "database not configured" {
		t.Fatal(err)
	}
}

func TestFeedbackRequirementDuplicateLeadBusinessReturnsFieldError(t *testing.T) {
	l := NewLifecycleAPILogic(context.Background(), nil)
	err := l.validateFeedbackRequirementBusinesses("space", &types.LifecycleCreateRequirementRequest{LeadBusinessID: "lead", BusinessIDs: []string{"lead"}})
	var field *FeedbackFieldValidationError
	if !errors.As(err, &field) || field.Fields["businessIds"] != "协作业务线不能包含主导业务线，请移除后重试" {
		t.Fatalf("got %v", err)
	}
}
