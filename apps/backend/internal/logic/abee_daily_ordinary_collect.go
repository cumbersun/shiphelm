package logic

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryDailyCollectionIndex interface {
	OrdinaryDailyJobQualified(context.Context, repo.AbeeDailySummaryJob, time.Duration) (bool, error)
	OrdinaryKnownThreadIDs(context.Context, repo.AbeeDailySummaryJob) ([]string, error)
	WindowMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	RecalledMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	AdvanceOrdinaryThreadCoverage(context.Context, repo.AbeeDailySummaryJob, time.Time, time.Time, []string, time.Duration) error
}

// CollectAbeeOrdinaryDailyJobMessages reads only the current join generation.
// A reply in a topic rooted before the join can enter the day; its old root is
// context only. The claim is requalified after all remote reads.
func CollectAbeeOrdinaryDailyJobMessages(ctx context.Context, reader AbeeDailyHistoryReader,
	index ordinaryDailyCollectionIndex, job repo.AbeeDailySummaryJob, membershipMaxAge time.Duration,
) (AbeeDailyCollection, error) {
	var empty AbeeDailyCollection
	if reader == nil || index == nil || job.GroupScope != "unbound" || !validOrdinaryDailyRun(job) ||
		job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil || job.WindowStart.IsZero() ||
		job.WindowEnd.IsZero() || !job.WindowStart.Before(job.WindowEnd) || !job.MembershipJoinedAt.Before(job.WindowEnd) ||
		membershipMaxAge < time.Second || membershipMaxAge > time.Hour {
		return empty, fmt.Errorf("ordinary Abee collection requires exact joined daily window")
	}
	qualified, err := index.OrdinaryDailyJobQualified(ctx, job, membershipMaxAge)
	if err != nil {
		return empty, err
	}
	if !qualified {
		return empty, fmt.Errorf("ordinary Abee daily claim is no longer qualified")
	}
	start := job.WindowStart
	if job.MembershipJoinedAt.After(start) {
		start = *job.MembershipJoinedAt
	}
	known, err := index.OrdinaryKnownThreadIDs(ctx, job)
	if err != nil {
		return empty, fmt.Errorf("read ordinary Abee topic index: %w", err)
	}
	recalled, err := index.RecalledMessageIDs(ctx, job.Environment, job.AppID, job.ChatID, start, job.WindowEnd)
	if err != nil {
		return empty, fmt.Errorf("read ordinary Abee recall events: %w", err)
	}
	messageIDs, err := index.WindowMessageIDs(ctx, job.Environment, job.AppID, job.ChatID, start, job.WindowEnd)
	if err != nil {
		return empty, fmt.Errorf("read ordinary Abee message index: %w", err)
	}
	result, err := collectAbeeDailyMessagesWithEditIsolation(ctx, reader, job.ChatID, start, job.WindowEnd, known, messageIDs...)
	if err != nil {
		return empty, err
	}
	if err := collectAbeeDailyRecentContext(ctx, reader, job, &result); err != nil {
		return empty, err
	}
	knownSet := make(map[string]bool, len(known))
	for _, id := range known {
		knownSet[id] = true
	}
	newThreadIDs := make([]string, 0)
	for _, id := range result.ThreadIDs {
		if !knownSet[id] {
			newThreadIDs = append(newThreadIDs, id)
		}
	}
	if len(newThreadIDs) > 0 {
		if err := index.AdvanceOrdinaryThreadCoverage(ctx, job, start,
			job.WindowEnd, newThreadIDs, membershipMaxAge); err != nil {
			return empty, fmt.Errorf("save ordinary Abee event-discovered topics: %w", err)
		}
	}
	qualified, err = index.OrdinaryDailyJobQualified(ctx, job, membershipMaxAge)
	if err != nil {
		return empty, err
	}
	if !qualified {
		return empty, fmt.Errorf("ordinary Abee daily claim changed during collection")
	}
	result.RecalledMessageIDs = recalled
	return result, nil
}
