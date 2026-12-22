package logic

import (
	"context"
	"encoding/json"
	"fmt"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoPrecheckRefreshRequest struct {
	cause error
	queue func(context.Context) error
}

func (e *abeeTodoPrecheckRefreshRequest) Error() string { return e.cause.Error() }
func (e *abeeTodoPrecheckRefreshRequest) Unwrap() error { return e.cause }

// Queue recognition rather than relaxing a failed evidence gate. The durable
// resource retry pipeline must recollect and run extraction + independent
// review again. It has no permission to create or reset a Task here.
func queueAbeeTodoPrecheckRefresh(ctx context.Context, item repo.AbeeTodoItem, runs abeeTodoRunLoader, pending abeeTodoResourceFailureRecorder) error {
	if runs == nil || pending == nil || item.Status != "PRECHECKING" || item.TaskGUID != "" {
		return fmt.Errorf("review refresh requires undispatched claim and durable readers")
	}
	run, err := runs.Load(ctx, item.RunID, item.Environment, item.AppID)
	if err != nil {
		return err
	}
	if run.ID != item.RunID || run.Environment != item.Environment || run.AppID != item.AppID || run.ChatID != item.ChatID || run.MembershipGeneration != item.MembershipGeneration || run.RunKind != item.RunKind || run.DebugRunID != item.DebugRunID || run.SourceEditMessageID != "" || run.SubmittedAt == nil || run.ReviewDisposition != "ready" || !repo.AbeeTodoReviewMatchesItem(run, item) {
		return fmt.Errorf("review refresh is outside original submitted scope")
	}
	failures := map[string]string{item.SourceMessageID: "PRECHECK_EVIDENCE_CHANGED"}
	var receipt struct {
		Candidates []repo.AbeeTodoCandidateReceipt `json:"candidate_receipts"`
	}
	if run.ResourcePartition != "" {
		if err := json.Unmarshal([]byte(run.ResourcePartition), &receipt); err != nil {
			return fmt.Errorf("review refresh has invalid dependency receipt")
		}
	}
	for _, c := range receipt.Candidates {
		if c.SourceMessageID == item.SourceMessageID && c.SourceVersion == item.SourceVersion && c.ItemKey == item.SourceItemKey && item.SourceItemKey != "" {
			if len(c.SupplementSourceIDs) > 20 {
				return fmt.Errorf("review refresh dependency count is invalid")
			}
			for _, id := range c.SupplementSourceIDs {
				if id == "" {
					return fmt.Errorf("review refresh dependency identity is invalid")
				}
				failures[id] = "PRECHECK_EVIDENCE_CHANGED"
			}
		}
	}
	return pending.RecordResourceFailures(ctx, repo.AbeeTodoResourceRetry{Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: run.MembershipGeneration, RunKind: run.RunKind, DebugRunID: run.DebugRunID, WindowStart: run.WindowStart, WindowEnd: run.WindowEnd}, failures)
}
