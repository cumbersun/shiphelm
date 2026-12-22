package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"testing"
)

type todoScopedInvalidReview struct{ todoBatchReviewer }

func (f *todoScopedInvalidReview) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	raw, _, err := f.todoBatchReviewer.AskWithSnapshot(ctx, in)
	if err != nil {
		return "", nil, err
	}
	var r AbeeTodoReview
	if err = json.Unmarshal([]byte(raw), &r); err != nil {
		return "", nil, err
	}
	for i := range r.Verdicts {
		if r.Verdicts[i].CandidateHandle == "c_om_00" {
			r.Verdicts[i].EvidenceQuote = "原文不存在的引文"
		}
	}
	b, err := json.Marshal(r)
	return string(b), nil, err
}
func TestTodoScopedReviewErrorKeepsAuditedSiblingsWithoutCoverageHoles(t *testing.T) {
	e, raw := todoBatchFixture(t)
	x := &todoReviewSequence{replies: []string{raw}}
	r := &todoScopedInvalidReview{}
	out, err := RunAbeeTodoAgents(context.Background(), x, r, e, &todoCheckpointFake{})
	if err != nil || !out.Ready || len(out.Accepted) != 12 || out.PendingSources["om_00"] == "" || out.PendingSources["om_01"] == "" || len(out.PendingSources) != 2 {
		t.Fatalf("scoped review lost independent receipts or dependency family: accepted=%d pending=%v err=%v", len(out.Accepted), out.PendingSources, err)
	}
	if x.calls != 1 {
		t.Fatal("repeated a validated extraction")
	}
	seen := map[string]bool{}
	for _, c := range out.Accepted {
		seen[c.SourceHandle] = true
		if out.PendingSources[c.SourceHandle] != "" {
			t.Fatal("failed review accepted")
		}
	}
	for _, s := range e.Sources {
		if !seen[s.Handle] && out.PendingSources[s.Handle] == "" {
			t.Fatalf("source silently lost from review and retry: %s", s.Handle)
		}
	}
}
