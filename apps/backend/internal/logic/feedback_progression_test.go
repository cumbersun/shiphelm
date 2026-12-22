package logic

import (
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func TestFeedbackDependencyCompletionGate(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		for _, state := range []struct {
			status            string
			complete, blocked bool
		}{{"ACTIVE", false, false}, {"DONE", true, false}, {"TERMINATED", false, true}} {
			status := state.status
			if kind == "issue" {
				status = map[string]string{"ACTIVE": "resolved", "DONE": "closed", "TERMINATED": "cancelled"}[status]
			}
			target := repo.FeedbackDependency{Kind: map[string]string{"suggestion": "requirement", "issue": "bug"}[kind], ID: "target", SpaceID: "space", Status: status}
			complete, err := feedbackDependenciesComplete(&repo.FeedbackTicketRecord{FeedbackType: kind, SpaceID: "space"}, []repo.FeedbackDependency{target})
			if state.blocked {
				var invalid *FeedbackFieldValidationError
				if !errors.As(feedbackSubmissionDependencyError(err), &invalid) || invalid.Fields["links"] == "" {
					t.Fatalf("dependency rejection must be actionable validation: %v", err)
				}
			}
			if complete != state.complete || (err != nil) != state.blocked {
				t.Fatalf("%s/%s: complete=%v err=%v", kind, status, complete, err)
			}
		}
	}
	row := &repo.FeedbackTicketRecord{FeedbackType: "suggestion", SpaceID: "space"}
	for _, targets := range [][]repo.FeedbackDependency{nil, {{Kind: "requirement", ID: "r", SpaceID: "other", Status: "DONE"}}, {{Kind: "bug", ID: "b", SpaceID: "space", Status: "closed"}}, {{Kind: "requirement", ID: "r", SpaceID: "space", Status: "DONE", Deleted: true}}, {{Kind: "requirement", ID: "r", SpaceID: "space", Status: "DONE", Missing: true}}, {{Kind: "requirement", ID: "r", SpaceID: "space", Status: ""}}} {
		complete, err := feedbackDependenciesComplete(row, targets)
		if complete || err == nil {
			t.Fatalf("unsafe targets accepted: %+v", targets)
		}
	}
	complete, err := feedbackDependenciesComplete(row, []repo.FeedbackDependency{{Kind: "requirement", ID: "r1", SpaceID: "space", Status: "DONE"}, {Kind: "requirement", ID: "r2", SpaceID: "space", Status: "ACTIVE"}})
	if complete || err != nil {
		t.Fatalf("must await all: %v %v", complete, err)
	}
}

func TestFeedbackProgressionGenerationAndEligibility(t *testing.T) {
	row := workflowRow("suggestion", "pending_acceptance", "acceptance")
	if err := acceptFeedback(row); err != nil {
		t.Fatal(err)
	}
	if row.ProcessingGeneration != 1 {
		t.Fatalf("generation=%d", row.ProcessingGeneration)
	}
	row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"有效建议","suggestionType":"功能优化","priority":"P1","complexity":"L1"}}`)
	if feedbackProgressionEligible(row, 1) {
		t.Fatal("draft alone must not advance")
	}
	row.ProcessingSubmitted = true
	if !feedbackProgressionEligible(row, 1) {
		t.Fatal("submitted eligible suggestion rejected")
	}
	row.IsSuspended = true
	if feedbackProgressionEligible(row, 1) {
		t.Fatal("suspended advanced")
	}
	row.IsSuspended = false
	if feedbackProgressionEligible(row, 0) {
		t.Fatal("old generation advanced")
	}
	row.Stage = "pending_confirmation"
	if feedbackProgressionEligible(row, 1) {
		t.Fatal("duplicate advanced")
	}
}

func TestFeedbackProgressionRechecksVisibleFieldsAndConclusions(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.ProcessingGeneration = 2
	row.ProcessingSubmitted = true
	for _, data := range []string{
		`{"suggestionEvaluation":{"conclusion":"无效建议"}}`,
		`{"suggestionEvaluation":{"conclusion":"无法判断","reply":"等待"}}`,
		`{"suggestionEvaluation":{"conclusion":"有效建议","suggestionType":"配置修改","priority":"P1","complexity":"L1"}}`,
	} {
		row.NodeData = repo.JSONBytes(data)
		if feedbackProgressionEligible(row, 2) {
			t.Fatalf("manual branch armed: %s", data)
		}
	}
	row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"有效建议","suggestionType":"功能优化","complexity":"L1"}}`)
	request, err := feedbackProgressionRequest(row)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := applyFeedbackWorkflow(row, request); err == nil || row.Stage != "processing" {
		t.Fatal("missing priority advanced")
	}
	row = workflowRow("issue", "pending_confirmation", "ts_confirmation")
	row.ProcessingGeneration = 7
	row.ProcessingSubmitted = true
	if err := returnIssueToProcessing(row); err != nil {
		t.Fatal(err)
	}
	if row.ProcessingGeneration != 8 || row.ProcessingSubmitted {
		t.Fatal("return did not invalidate old generation")
	}
}

func TestFeedbackProgressionDiagnosticsAndBackoff(t *testing.T) {
	job := repo.FeedbackProgressionJob{Status: "retry", LastError: "private sql connection error"}
	if got := feedbackProgressionPublicError(job); got == job.LastError || got == "" {
		t.Fatal("private diagnostic exposed or lost")
	}
	job.Status = "blocked"
	job.LastError = "关联需求已删除"
	if feedbackProgressionPublicError(job) != job.LastError {
		t.Fatal("actionable compensation reason lost")
	}
	if feedbackProgressionBackoff(0).Seconds() != 5 || feedbackProgressionBackoff(100).Seconds() != 320 {
		t.Fatal("retry backoff is unbounded")
	}
	if feedbackProgressionKey("id", 1) == feedbackProgressionKey("id", 2) {
		t.Fatal("generation not in idempotency key")
	}
}

func TestFeedbackProgressionNotifiesOnlyStatusChanges(t *testing.T) {
	targets := []repo.FeedbackDependency{{ID: "id", Kind: "requirement", Status: "ACTIVE", UpdatedAt: time.Now()}}
	revision, state := feedbackDependencyRevision(targets), repo.FeedbackDependencyState(targets)
	targets[0].Title = "只修改名称"
	targets[0].UpdatedAt = targets[0].UpdatedAt.Add(time.Second)
	if feedbackDependencyRevision(targets) == revision || repo.FeedbackDependencyState(targets) != state {
		t.Fatal("title update confused with status change")
	}
	targets[0].Status = "DONE"
	if repo.FeedbackDependencyState(targets) == state {
		t.Fatal("real state change not detected")
	}
}

func TestFeedbackDependencyInfrastructureFailureRemainsUncertain(t *testing.T) {
	err := errors.New("database unavailable")
	if feedbackSubmissionDependencyError(err) != err {
		t.Fatal("infrastructure error must remain unchanged")
	}
}
