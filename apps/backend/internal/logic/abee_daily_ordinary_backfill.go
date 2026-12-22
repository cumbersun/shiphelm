package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeOrdinaryThreadIndex interface {
	OrdinaryThreadCursor(context.Context, repo.AbeeDailySummaryJob) (time.Time, error)
	AdvanceOrdinaryThreadCoverage(context.Context, repo.AbeeDailySummaryJob, time.Time, time.Time, []string, time.Duration) error
}

// BackfillAbeeOrdinaryThreads discovers topics from the current join instant
// through the frozen daily window. Each successful paginated window advances
// its generation-scoped cursor; an error leaves that window unmarked.
func BackfillAbeeOrdinaryThreads(ctx context.Context, reader AbeeDailyHistoryReader, index abeeOrdinaryThreadIndex,
	job repo.AbeeDailySummaryJob, maxWindows int, membershipMaxAge time.Duration,
) (bool, error) {
	if reader == nil || index == nil || job.GroupScope != "unbound" || !validOrdinaryDailyRun(job) ||
		job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil || job.MembershipJoinedAt.IsZero() ||
		job.WindowEnd.IsZero() || !job.MembershipJoinedAt.Before(job.WindowEnd) || job.WindowEnd.After(time.Now()) ||
		strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" || strings.TrimSpace(job.ChatID) == "" ||
		maxWindows < 1 || maxWindows > 100 || membershipMaxAge < time.Second || membershipMaxAge > time.Hour {
		return false, fmt.Errorf("ordinary Abee topic backfill requires completed joined daily window and bounded budgets")
	}
	cursor, err := index.OrdinaryThreadCursor(ctx, job)
	if err != nil {
		return false, fmt.Errorf("read ordinary Abee topic cursor: %w", err)
	}
	if cursor.Before(*job.MembershipJoinedAt) || cursor.After(job.WindowEnd) {
		return false, fmt.Errorf("ordinary Abee topic cursor is outside joined window")
	}
	for n := 0; n < maxWindows && cursor.Before(job.WindowEnd); n++ {
		if err := ensureAbeeCurrentMember(ctx, reader, job.ChatID); err != nil {
			return false, err
		}
		end := cursor.Add(24 * time.Hour)
		if end.After(job.WindowEnd) {
			end = job.WindowEnd
		}
		messages, err := reader.ListChatMessages(ctx, job.ChatID, cursor, end)
		if err != nil {
			return false, fmt.Errorf("read ordinary Abee topic history: %w", err)
		}
		ids := make([]string, 0, len(messages))
		for _, message := range messages {
			include, err := abeeHistoryMessageInWindow(message, job.ChatID, cursor, end)
			if err != nil {
				return false, fmt.Errorf("ordinary Abee topic history contains message outside requested window")
			}
			if !include {
				continue
			}
			if id := strings.TrimSpace(message.ThreadID); id != "" {
				ids = append(ids, id)
			}
		}
		if err := index.AdvanceOrdinaryThreadCoverage(ctx, job, cursor, end, ids, membershipMaxAge); err != nil {
			return false, fmt.Errorf("save ordinary Abee topic coverage: %w", err)
		}
		cursor = end
	}
	if cursor.Before(job.WindowEnd) {
		return false, ErrAbeeBackfillBudgetExceeded
	}
	return true, nil
}
