package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeTodoWindowProgressRepository struct{ db *gorm.DB }

func NewAbeeTodoWindowProgressRepository(db *gorm.DB) *AbeeTodoWindowProgressRepository {
	return &AbeeTodoWindowProgressRepository{db: db}
}

func (r *AbeeTodoWindowProgressRepository) validScope(environment, appID, chatID string, generation int) bool {
	return r != nil && r.db != nil && generation > 0 &&
		strings.TrimSpace(environment) != "" && environment == strings.TrimSpace(environment) &&
		strings.TrimSpace(appID) != "" && appID == strings.TrimSpace(appID) &&
		strings.TrimSpace(chatID) != "" && chatID == strings.TrimSpace(chatID)
}

// Cursor initializes a generation once. Changing a later caller's baseline
// never silently skips already pending windows after a restart or config edit.
func (r *AbeeTodoWindowProgressRepository) Cursor(ctx context.Context, environment, appID, chatID string, generation int, baseline time.Time) (time.Time, error) {
	if !r.validScope(environment, appID, chatID, generation) || baseline.IsZero() {
		return time.Time{}, fmt.Errorf("Abee TODO progress requires exact scope and baseline")
	}
	var row struct {
		Until time.Time `gorm:"column:processed_until"`
	}
	result := r.db.WithContext(ctx).Raw(`
INSERT INTO lark_abee_group_todo_window_progress
  (environment, app_id, chat_id, membership_generation, baseline, processed_until)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (environment, app_id, chat_id, membership_generation) DO UPDATE SET
  processed_until = lark_abee_group_todo_window_progress.processed_until
RETURNING processed_until`, environment, appID, chatID, generation, baseline.UTC(), baseline.UTC()).Scan(&row)
	if result.Error != nil {
		return time.Time{}, fmt.Errorf("read Abee TODO progress: %w", result.Error)
	}
	if result.RowsAffected != 1 || row.Until.IsZero() {
		return time.Time{}, fmt.Errorf("Abee TODO progress returned no cursor")
	}
	return row.Until, nil
}

// Advance is a CAS gated by a matching, committed review receipt. It cannot
// turn a frozen, failed or deferred run into a processed empty interval.
func (r *AbeeTodoWindowProgressRepository) Advance(ctx context.Context, environment, appID, chatID string, generation int, start, end time.Time, runID string) error {
	if !r.validScope(environment, appID, chatID, generation) || start.IsZero() || !start.Before(end) ||
		end.Sub(start) >= 24*time.Hour || strings.TrimSpace(runID) == "" {
		return fmt.Errorf("Abee TODO progress advance requires one exact reviewed window")
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_group_todo_window_progress AS p
SET processed_until = ?, updated_at = now()
WHERE p.environment = ? AND p.app_id = ? AND p.chat_id = ? AND p.membership_generation = ?
  AND p.processed_until = ?
  AND EXISTS (
    SELECT 1 FROM lark_abee_group_todo_runs AS r
    WHERE r.id = ?::uuid AND r.environment = p.environment AND r.app_id = p.app_id
      AND r.chat_id = p.chat_id AND r.membership_generation = p.membership_generation
      AND r.run_kind = 'daily' AND r.window_start = ? AND r.window_end = ?
      AND (r.review_disposition = 'no_todo' OR
           (r.review_disposition = 'ready' AND r.submitted_at IS NOT NULL))
  )`, end.UTC(), environment, appID, chatID, generation, start.UTC(), runID, start.UTC(), end.UTC())
	if result.Error != nil {
		return fmt.Errorf("advance Abee TODO progress: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("Abee TODO progress cannot advance without contiguous terminal review")
	}
	return nil
}
