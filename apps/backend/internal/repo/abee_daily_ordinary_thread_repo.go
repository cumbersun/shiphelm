package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// OrdinaryThreadCursor returns the next unverified instant in this exact join
// generation. It never borrows the auto-requirement group's topic index.
func (r *abeeDailySummaryJobRepository) OrdinaryThreadCursor(ctx context.Context, job AbeeDailySummaryJob) (time.Time, error) {
	if err := r.validOrdinaryThreadJob(job); err != nil {
		return time.Time{}, err
	}
	var row struct {
		CoveredFrom  *time.Time `gorm:"column:covered_from"`
		CoveredUntil *time.Time `gorm:"column:covered_until"`
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT covered_from, covered_until FROM lark_abee_daily_ordinary_thread_coverage
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ?`,
		job.Environment, job.AppID, job.ChatID, job.MembershipGeneration).Scan(&row).Error
	if err != nil {
		return time.Time{}, fmt.Errorf("read ordinary Abee topic cursor: %w", err)
	}
	if row.CoveredUntil == nil {
		return *job.MembershipJoinedAt, nil
	}
	if row.CoveredFrom == nil || !row.CoveredFrom.Equal(*job.MembershipJoinedAt) || row.CoveredUntil.Before(*job.MembershipJoinedAt) {
		return time.Time{}, fmt.Errorf("ordinary Abee topic coverage does not start at join")
	}
	return *row.CoveredUntil, nil
}

// AdvanceOrdinaryThreadCoverage atomically saves topic IDs and the interval
// proven by one complete paginated chat-history read. A fresh membership
// snapshot and exact generation are checked again at commit time.
func (r *abeeDailySummaryJobRepository) AdvanceOrdinaryThreadCoverage(ctx context.Context, job AbeeDailySummaryJob,
	start, end time.Time, threadIDs []string, maxAge time.Duration,
) error {
	if err := r.validOrdinaryThreadJob(job); err != nil {
		return err
	}
	if err := r.ordinaryScope(job.Environment, job.AppID, maxAge); err != nil {
		return err
	}
	if start.Before(*job.MembershipJoinedAt) || !start.Before(end) || end.After(job.WindowEnd) || end.After(time.Now()) || end.Sub(start) > 24*time.Hour {
		return fmt.Errorf("ordinary Abee topic window is outside the joined, completed day")
	}
	unique := make(map[string]bool, len(threadIDs))
	for _, id := range threadIDs {
		if id == "" || id != strings.TrimSpace(id) || len(id) > 128 {
			return fmt.Errorf("ordinary Abee topic ID is invalid")
		}
		unique[id] = true
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var membership struct {
			JoinedAt time.Time `gorm:"column:joined_at"`
		}
		current := tx.Raw(`
SELECT m.joined_at FROM lark_abee_group_memberships m
JOIN lark_abee_group_membership_refreshes f
  ON f.environment = m.environment AND f.app_id = m.app_id
WHERE m.environment = ? AND m.app_id = ? AND m.chat_id = ?
  AND m.state = 'joined' AND m.generation = ? AND m.joined_at = ?
  AND f.refreshed_at BETWEEN now() - (? * interval '1 second') AND now()
  AND NOT EXISTS (SELECT 1 FROM lark_chat_bindings b
                  WHERE b.chat_id = m.chat_id AND b.deleted_at IS NULL`+ordinaryBindingFilterSQL(r.ordinaryAllChats)+`)
FOR UPDATE OF m`, job.Environment, job.AppID, job.ChatID, job.MembershipGeneration,
			job.MembershipJoinedAt.UTC(), maxAge.Seconds()).Scan(&membership)
		if current.Error != nil {
			return fmt.Errorf("verify ordinary Abee topic membership: %w", current.Error)
		}
		if current.RowsAffected != 1 || !membership.JoinedAt.Equal(*job.MembershipJoinedAt) {
			return fmt.Errorf("ordinary Abee topic membership is stale or changed")
		}
		var coverage struct {
			CoveredFrom  time.Time `gorm:"column:covered_from"`
			CoveredUntil time.Time `gorm:"column:covered_until"`
		}
		prior := tx.Raw(`SELECT covered_from, covered_until FROM lark_abee_daily_ordinary_thread_coverage
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ? FOR UPDATE`,
			job.Environment, job.AppID, job.ChatID, job.MembershipGeneration).Scan(&coverage)
		if prior.Error != nil {
			return fmt.Errorf("read ordinary Abee topic coverage: %w", prior.Error)
		}
		if prior.RowsAffected == 0 {
			if !start.Equal(*job.MembershipJoinedAt) {
				return fmt.Errorf("ordinary Abee topic coverage must start at join")
			}
		} else if !coverage.CoveredFrom.Equal(*job.MembershipJoinedAt) || coverage.CoveredUntil.Before(start) {
			return fmt.Errorf("ordinary Abee topic coverage has a gap")
		}
		for id := range unique {
			if err := tx.Exec(`INSERT INTO lark_abee_daily_ordinary_threads
  (environment, app_id, chat_id, membership_generation, thread_id)
VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				job.Environment, job.AppID, job.ChatID, job.MembershipGeneration, id).Error; err != nil {
				return fmt.Errorf("save ordinary Abee topic ID: %w", err)
			}
		}
		if prior.RowsAffected == 0 {
			if err := tx.Exec(`INSERT INTO lark_abee_daily_ordinary_thread_coverage
  (environment, app_id, chat_id, membership_generation, covered_from, covered_until)
VALUES (?, ?, ?, ?, ?, ?)`, job.Environment, job.AppID, job.ChatID,
				job.MembershipGeneration, job.MembershipJoinedAt.UTC(), end.UTC()).Error; err != nil {
				return fmt.Errorf("start ordinary Abee topic coverage: %w", err)
			}
		} else if end.After(coverage.CoveredUntil) {
			if err := tx.Exec(`UPDATE lark_abee_daily_ordinary_thread_coverage
SET covered_until = ?, updated_at = now()
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ?`,
				end.UTC(), job.Environment, job.AppID, job.ChatID, job.MembershipGeneration).Error; err != nil {
				return fmt.Errorf("advance ordinary Abee topic coverage: %w", err)
			}
		}
		return nil
	})
}

func (r *abeeDailySummaryJobRepository) OrdinaryKnownThreadIDs(ctx context.Context, job AbeeDailySummaryJob) ([]string, error) {
	if err := r.validOrdinaryThreadJob(job); err != nil {
		return nil, err
	}
	var rows []struct {
		ThreadID string `gorm:"column:thread_id"`
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT thread_id FROM lark_abee_daily_ordinary_threads
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ? ORDER BY thread_id`,
		job.Environment, job.AppID, job.ChatID, job.MembershipGeneration).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("read ordinary Abee topic IDs: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ThreadID)
	}
	return ids, nil
}

func (r *abeeDailySummaryJobRepository) validOrdinaryThreadJob(job AbeeDailySummaryJob) error {
	if r == nil || r.db == nil || job.GroupScope != "unbound" || !r.validOrdinaryMode() ||
		(job.RunKind != "daily" && job.RunKind != "debug") ||
		(job.RunKind == "daily" && (job.DebugRunID != "" || r.ordinaryDebugRunID != "")) ||
		(job.RunKind == "debug" && (job.Environment != "test" || job.DebugRunID == "" || !r.ordinaryDebugMatches(job))) ||
		job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil || job.MembershipJoinedAt.IsZero() ||
		job.WindowEnd.IsZero() || !job.MembershipJoinedAt.Before(job.WindowEnd) ||
		strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" || strings.TrimSpace(job.ChatID) == "" ||
		(r.testEnvironment != "" && (job.Environment != r.testEnvironment || job.AppID != r.testAppID)) ||
		(r.testChatID != "" && job.ChatID != r.testChatID) {
		return fmt.Errorf("ordinary Abee topic index requires exact joined daily job")
	}
	return nil
}
