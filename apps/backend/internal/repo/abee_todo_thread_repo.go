package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AbeeTodoThreadRepository keeps old topic identities and complete historical
// coverage separate for each bot membership generation. No message body is
// persisted here and a partial Lark page must never advance coverage.
type AbeeTodoThreadRepository struct{ db *gorm.DB }

func NewAbeeTodoThreadRepository(db *gorm.DB) *AbeeTodoThreadRepository {
	return &AbeeTodoThreadRepository{db: db}
}

func (r *AbeeTodoThreadRepository) validScope(environment, appID, chatID string, generation int) bool {
	return r != nil && r.db != nil && generation > 0 &&
		strings.TrimSpace(environment) != "" && environment == strings.TrimSpace(environment) &&
		strings.TrimSpace(appID) != "" && appID == strings.TrimSpace(appID) &&
		strings.TrimSpace(chatID) != "" && chatID == strings.TrimSpace(chatID)
}

// CoverageBaseline retains the start of existing coverage in this exact
// membership generation, so a later scheduler baseline cannot skip a gap.
func (r *AbeeTodoThreadRepository) CoverageBaseline(ctx context.Context, environment, appID, chatID string, generation int, requested time.Time) (time.Time, error) {
	if !r.validScope(environment, appID, chatID, generation) || requested.IsZero() {
		return time.Time{}, fmt.Errorf("Abee TODO coverage baseline requires exact scope and time")
	}
	var row struct {
		From time.Time `gorm:"column:covered_from"`
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT covered_from FROM lark_abee_group_todo_thread_coverage
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ?`, environment, appID, chatID, generation).Scan(&row).Error; err != nil {
		return time.Time{}, fmt.Errorf("read Abee TODO coverage baseline: %w", err)
	}
	if !row.From.IsZero() && row.From.Before(requested) {
		return row.From, nil
	}
	return requested, nil
}

// BackfillCursor returns the requested baseline until contiguous coverage
// reaches it; a later run can then resume at covered_until.
func (r *AbeeTodoThreadRepository) BackfillCursor(ctx context.Context, environment, appID, chatID string, generation int, baseline time.Time) (time.Time, error) {
	if !r.validScope(environment, appID, chatID, generation) || baseline.IsZero() {
		return time.Time{}, fmt.Errorf("Abee TODO backfill cursor requires exact scope and baseline")
	}
	var row struct {
		From  time.Time `gorm:"column:covered_from"`
		Until time.Time `gorm:"column:covered_until"`
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT covered_from, covered_until FROM lark_abee_group_todo_thread_coverage
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ?`,
		environment, appID, chatID, generation).Scan(&row).Error; err != nil {
		return time.Time{}, fmt.Errorf("read Abee TODO thread coverage: %w", err)
	}
	if !row.From.IsZero() && !row.From.After(baseline) && row.Until.After(baseline) {
		return row.Until, nil
	}
	return baseline, nil
}

func (r *AbeeTodoThreadRepository) CoverageReady(ctx context.Context, environment, appID, chatID string, generation int, baseline, through time.Time) (bool, error) {
	if !r.validScope(environment, appID, chatID, generation) || baseline.IsZero() || !baseline.Before(through) {
		return false, fmt.Errorf("Abee TODO thread coverage requires exact scope and interval")
	}
	var row struct {
		Ready bool `gorm:"column:ready"`
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT EXISTS (
  SELECT 1 FROM lark_abee_group_todo_thread_coverage
  WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ?
    AND covered_from <= ? AND covered_until >= ?
) AS ready`, environment, appID, chatID, generation, baseline.UTC(), through.UTC()).Scan(&row).Error; err != nil {
		return false, fmt.Errorf("check Abee TODO thread coverage: %w", err)
	}
	return row.Ready, nil
}

func (r *AbeeTodoThreadRepository) MarkCovered(ctx context.Context, environment, appID, chatID string, generation int, start, end time.Time) error {
	if !r.validScope(environment, appID, chatID, generation) || start.IsZero() || !start.Before(end) {
		return fmt.Errorf("Abee TODO covered window requires exact scope and interval")
	}
	result := r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_group_todo_thread_coverage
  (environment, app_id, chat_id, membership_generation, covered_from, covered_until)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (environment, app_id, chat_id, membership_generation) DO UPDATE SET
  covered_from = LEAST(lark_abee_group_todo_thread_coverage.covered_from, EXCLUDED.covered_from),
  covered_until = GREATEST(lark_abee_group_todo_thread_coverage.covered_until, EXCLUDED.covered_until),
  updated_at = now()
WHERE EXCLUDED.covered_from <= lark_abee_group_todo_thread_coverage.covered_until
  AND EXCLUDED.covered_until >= lark_abee_group_todo_thread_coverage.covered_from`,
		environment, appID, chatID, generation, start.UTC(), end.UTC())
	if result.Error != nil {
		return fmt.Errorf("mark Abee TODO thread coverage: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("Abee TODO thread coverage has a gap")
	}
	return nil
}

func (r *AbeeTodoThreadRepository) Remember(ctx context.Context, environment, appID, chatID string, generation int, threadIDs []string) error {
	if !r.validScope(environment, appID, chatID, generation) {
		return fmt.Errorf("Abee TODO thread identity requires exact scope")
	}
	unique := map[string]bool{}
	ids := make([]string, 0, len(threadIDs))
	for _, id := range threadIDs {
		if strings.TrimSpace(id) == "" || id != strings.TrimSpace(id) {
			return fmt.Errorf("Abee TODO thread identity is invalid")
		}
		if !unique[id] {
			unique[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if err := r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_group_todo_threads
  (environment, app_id, chat_id, membership_generation, thread_id)
SELECT ?, ?, ?, ?, ids.thread_id
FROM jsonb_array_elements_text(?::jsonb) AS ids(thread_id)
ON CONFLICT (environment, app_id, chat_id, membership_generation, thread_id) DO NOTHING`,
		environment, appID, chatID, generation, string(encoded)).Error; err != nil {
		return fmt.Errorf("remember Abee TODO threads: %w", err)
	}
	return nil
}

func (r *AbeeTodoThreadRepository) KnownThreadIDs(ctx context.Context, environment, appID, chatID string, generation int) ([]string, error) {
	if !r.validScope(environment, appID, chatID, generation) {
		return nil, fmt.Errorf("Abee TODO known threads require exact scope")
	}
	var rows []struct {
		ThreadID string `gorm:"column:thread_id"`
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT thread_id FROM lark_abee_group_todo_threads
WHERE environment = ? AND app_id = ? AND chat_id = ? AND membership_generation = ?
ORDER BY thread_id`, environment, appID, chatID, generation).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("read Abee TODO known threads: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ThreadID)
	}
	return ids, nil
}
