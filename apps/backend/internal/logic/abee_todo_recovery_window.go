package logic

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

// Only the complete live preflight can attest a backend recovery window.
// An expert's JSON or an arbitrary short batch cannot set this permission.
func authorizeAbeeTodoRecoveryWindow(ctx context.Context, runs abeeTodoRunLoader, run repo.AbeeTodoRun, item repo.AbeeTodoItem,
	e AbeeTodoEvidence, p abeeTodoResourcePartition) (bool, error) {
	if p.RecoveryParentRunID != "" {
		if p.RecoveryParentRunID == run.ID {
			return false, fmt.Errorf("recovery parent cannot be its own run")
		}
		parent, err := runs.Load(ctx, p.RecoveryParentRunID, item.Environment, item.AppID)
		if err != nil {
			return false, err
		}
		pp, err := decodeAbeeTodoResourcePartition(parent.ResourcePartition)
		if err != nil {
			return false, err
		}
		if parent.Environment != run.Environment || parent.AppID != run.AppID || parent.ChatID != run.ChatID || parent.MembershipGeneration != run.MembershipGeneration || parent.RunKind != run.RunKind || parent.DebugRunID != run.DebugRunID || parent.ContractDigest != run.ContractDigest || parent.ReviewDisposition != "deferred" || parent.SubmittedAt != nil || parent.ReviewDigest == "" || !run.WindowStart.Equal(parent.WindowStart) || !run.WindowEnd.After(parent.WindowEnd) || len(pp.ReviewSourceFailures) == 0 || len(e.Sources) >= len(pp.CollectedSourceHandles) || len(p.RetrySourceHandles) != len(e.Sources) {
			return false, fmt.Errorf("recovery window lost its exact deferred parent")
		}
		known, wanted := map[string]bool{}, map[string]bool{}
		for _, id := range pp.CollectedSourceHandles {
			known[id] = true
		}
		for _, id := range p.RetrySourceHandles {
			wanted[id] = true
		}
		for _, s := range e.Sources {
			if !known[s.Handle] || !wanted[s.Handle] || pp.ReviewSourceFailures[s.Handle] != "" {
				return false, fmt.Errorf("recovery action escaped its parent's healthy partition")
			}
		}
		return true, nil
	}
	// Compatibility for already submitted, genuinely re-reviewed one-source
	// revisions: require the original durable retry and its monotonic attempt.
	// Never rewrite that run or its item's identity merely to add a marker.
	if len(e.Sources) != 1 || len(p.RetrySourceHandles) != 1 || p.RetrySourceHandles[0] != item.SourceMessageID || p.RetryAttempt < 1 || run.WindowEnd.Sub(run.WindowStart) != time.Second {
		return false, nil
	}
	reader, ok := runs.(interface {
		AuthorizeSourceRevisionWindow(context.Context, repo.AbeeTodoRun, repo.AbeeTodoItem, time.Time, time.Time) (bool, error)
	})
	if !ok {
		return false, nil
	}
	source := e.Sources[0]
	if source.Handle != item.SourceMessageID || source.Version != item.SourceVersion || source.FromOtherChat || source.UpperMessageID != "" {
		return false, nil
	}
	created, cerr := time.Parse(time.RFC3339Nano, source.CreatedAt)
	updated, uerr := time.Parse(time.RFC3339Nano, source.UpdatedAt)
	if cerr != nil || uerr != nil || !created.Before(run.WindowStart) || updated.Before(run.WindowStart) || !updated.Before(run.WindowEnd) {
		return false, nil
	}
	return reader.AuthorizeSourceRevisionWindow(ctx, run, item, created, updated)
}
