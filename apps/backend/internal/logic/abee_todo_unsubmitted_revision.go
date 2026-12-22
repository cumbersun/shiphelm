package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

// A source edited before its first item exists has no same-GUID editor to take
// over. Read its real latest revision in its own time window under the original
// retry claim, rather than repeatedly asking for an unavailable old version.
func collectAbeeTodoUnsubmittedRevision(ctx context.Context, claim repo.AbeeTodoResourceRetry, reader abeeTodoHistorySourceReader,
	index abeeTodoThreadIndex, items abeeTodoReviewedSubmissionStore, membership abeeTodoMembershipReader, group AbeeTodoGroupContext,
	input AbeeTodoAgentRunInput, now func() time.Time) (AbeeTodoEvidence, bool, error) {
	var empty AbeeTodoEvidence
	var failed map[string]string
	if json.Unmarshal(claim.FailedSources, &failed) != nil || len(failed) != 1 {
		return empty, false, nil
	}
	id := ""
	for source, code := range failed {
		if code == "SOURCE_CHANGED_AFTER_WINDOW" {
			id = source
		}
	}
	if id == "" {
		return empty, false, nil
	}
	if claim.Environment != input.Environment || claim.AppID != input.AppID || claim.RunKind != input.RunKind || claim.DebugRunID != input.DebugRunID || group.ChatID != claim.ChatID {
		return empty, false, fmt.Errorf("unsubmitted revision claim scope changed")
	}
	store, ok := items.(interface {
		SourceEditItems(context.Context, repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoItem, error)
	})
	if !ok {
		return empty, false, nil
	}
	prior, err := store.SourceEditItems(ctx, repo.AbeeTodoSourceRecheck{Environment: claim.Environment, AppID: claim.AppID, ChatID: claim.ChatID, SourceMessageID: id, MembershipGeneration: claim.MembershipGeneration})
	if err != nil {
		return empty, false, err
	}
	// All statuses count, especially UNKNOWN. Existing items keep their original
	// create token and the same-item edit/reconciliation pipeline.
	if len(prior) != 0 {
		return empty, false, nil
	}
	rows, err := reader.GetMessageContents(ctx, id)
	if err != nil {
		return empty, false, err
	}
	if len(rows) != 1 || rows[0].MessageID != id || rows[0].ChatID != claim.ChatID || rows[0].Deleted || rows[0].Sender.SenderType != "user" || rows[0].Sender.ID == "" {
		return empty, false, fmt.Errorf("unsubmitted revision requires its exact live original source")
	}
	m := rows[0]
	created, createErr := parseAbeeMessageTime(m.CreateTime)
	updated, updateErr := parseAbeeMessageTime(m.UpdateTime)
	if createErr != nil || updateErr != nil || created.Before(claim.WindowStart) || !created.Before(claim.WindowEnd) || !updated.After(created) || updated.Before(claim.WindowEnd) || updated.After(now()) {
		return empty, false, fmt.Errorf("unsubmitted revision is outside original claim or verified update time")
	}
	start, end := updated.Truncate(time.Second), updated.Truncate(time.Second).Add(time.Second)
	if now().Before(end) {
		return empty, false, fmt.Errorf("unsubmitted revision window has not closed")
	}
	status, err := membership.Status(ctx, input.Environment, input.AppID, claim.ChatID, now(), input.MembershipMaxAge)
	if err != nil {
		return empty, false, err
	}
	baseline, err := AbeeTodoFormalBaseline(status, now())
	if err != nil || status.Generation != claim.MembershipGeneration || group.MembershipGeneration != claim.MembershipGeneration || baseline.After(claim.WindowStart) {
		return empty, false, fmt.Errorf("unsubmitted revision membership changed")
	}
	covered, err := index.CoverageReady(ctx, input.Environment, input.AppID, claim.ChatID, claim.MembershipGeneration, baseline, start)
	if err != nil {
		return empty, false, err
	}
	if !covered {
		return empty, false, ErrAbeeThreadCoverageUnknown
	}
	known, err := index.KnownThreadIDs(ctx, input.Environment, input.AppID, claim.ChatID, claim.MembershipGeneration)
	if err != nil {
		return empty, false, err
	}
	evidence, err := CollectAbeeTodoWindowEvidence(ctx, reader, membership, AbeeTodoWindowCollectionInput{
		Environment: input.Environment, AppID: input.AppID, RunKind: input.RunKind, DebugRunID: input.DebugRunID, Group: group,
		WindowStart: start, WindowEnd: end, CoverageComplete: true, KnownThreadIDs: known, IndexedMessageIDs: []string{id},
		RetrySourceIDs: []string{id}, RetryAttempt: claim.AttemptCount, MembershipMaxAge: input.MembershipMaxAge, ResourceLookup: input.ResourceLookup,
		ResourceFailures: abeeTodoReadOnlyResourceFailures{},
	}, now)
	return evidence, true, err
}
