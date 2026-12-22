package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestV2FeedbackActivityTypeAccepted(t *testing.T) {
	if value, err := normalizeAgentActivityObjectType("feedback"); err != nil || value != "feedback" {
		t.Fatalf("feedback not supported: %q %v", value, err)
	}
}
func TestV2FeedbackReferenceKinds(t *testing.T) {
	for _, ref := range []string{"MIS-1", "WI-1", "REQ-1", "FB-0", "bogus"} {
		if _, err := normalizeAgentFeedbackNumber(ref); err == nil {
			t.Errorf("accepted wrong entity ref %s", ref)
		}
	}
	if n, err := normalizeAgentFeedbackNumber("fb-0012"); err != nil || n != "FB-12" {
		t.Fatalf("canonical feedback no %q %v", n, err)
	}
}

func TestV2ReleaseQueryValidation(t *testing.T) {
	l := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	for _, r := range []AgentReleaseQueryRequest{{Mode: "deploy"}, {Mode: "day", Date: "2026-02-30"}, {Mode: "day", Date: "1999-01-01"}, {Mode: "overview", Date: "2026-11-06"}, {PageSize: 1000}, {ClientType: "unknown"}} {
		if _, err := l.QueryAgentReleases(&r); !errors.Is(err, ErrAgentValidation) {
			t.Errorf("invalid release query %+v: %v", r, err)
		}
	}
	if got := ClassifyAgentMCPError(ErrFeedbackReadDenied); got.Code != "OBJECT_NOT_FOUND" {
		t.Fatal("feedback existence leaked", got)
	}
}
