package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestV3IterationPreviewBoundsAndWriteGuards(t *testing.T) {
	l := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	for _, r := range []types.IterationCalendarPreviewRequest{{Type: "week", Count: 1000}, {Type: "normal", Count: 1}, {Type: "week", StartDate: "invalid", Count: 1}} {
		if _, e := l.PreviewAgentIterations(&r); !errors.Is(e, ErrAgentValidation) {
			t.Fatalf("invalid preview not rejected: %v", e)
		}
	}
}
