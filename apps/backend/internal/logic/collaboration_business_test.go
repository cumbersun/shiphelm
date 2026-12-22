package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
	"time"
)

type collaborationTagsFake struct {
	repo.RequirementTagRepository
	err error
}

func (f collaborationTagsFake) ListByRequirementID(context.Context, string) ([]repo.TagRecord, error) {
	return []repo.TagRecord{{Code: review.CollaborationTagPromo}}, f.err
}
func TestCollaborationCurrentValuesDoNotRewriteConfirmationHistory(t *testing.T) {
	sc := &svc.ServiceContext{RequirementTagRepo: collaborationTagsFake{}}
	l := &CollaborationAssessmentLogic{ctx: context.Background(), svcCtx: sc}
	now := time.Now()
	round := &review.CollaborationAssessmentRound{Confirmation: &review.CollaborationConfirmation{
		ConfirmedAt: &now, ConfirmedValues: review.CollaborationDecisionValues{
			Promotion: "no", TsNotificationForms: []string{"none"}, SeoAcceptance: "no", RiskAcceptance: "no", SecurityAcceptance: "no", GatepayContractChange: "not_involved",
		}}}
	view := l.view(&collaborationParentRow{RequirementID: "req"}, &review.CollaborationAssessmentUnit{Status: review.CollaborationConfirmed}, round, "", "", true)
	if view.Decisions.Promotion.Value != "yes" {
		t.Fatal("current values must read requirement tags")
	}
	if view.Confirmation.ConfirmedValues.Promotion.Value != "no" {
		t.Fatal("current tags overwrote confirmation history")
	}
	if round.Confirmation.ConfirmedValues.Promotion != "no" {
		t.Fatal("stored round was mutated")
	}
}

// A storage failure must not become six default "no" values in a Workflow.
func TestCollaborationCurrentReadPropagatesStorageFailure(t *testing.T) {
	failure := errors.New("tags unavailable")
	sc := &svc.ServiceContext{RequirementTagRepo: collaborationTagsFake{err: failure}}
	l := NewLifecycleAPILogic(context.Background(), sc)
	_, err := l.readWorkflowCollaboration("req")
	if !errors.Is(err, failure) {
		t.Fatalf("read failure lost: %v", err)
	}
}
