package repo

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailyThreadRepository interface {
	WindowMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	EligibleAutoChats(context.Context) ([]string, error)
	BackfillCursor(context.Context, string, string, string) (time.Time, error)
	RecalledMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	KnownThreadIDs(context.Context, string, string, string) ([]string, error)
	Remember(context.Context, string, string, string, []string) error
	CoverageReady(context.Context, string, string, string, time.Time) (bool, error)
	MarkCovered(context.Context, string, string, string, time.Time, time.Time) error
}

func (r *abeeDailyThreadRepository) EligibleAutoChats(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("Abee daily thread repository requires database")
	}
	var rows []struct {
		ChatID string `gorm:"column:chat_id"`
	}
	chatFilter := ""
	args := []any{}
	if r.testChatID != "" {
		chatFilter = " AND chat_id = ?"
		args = append(args, r.testChatID)
	}
	if r.maxAgeMonths > 0 {
		chatFilter += ` AND (SELECT MIN(old.created_at) FROM lark_chat_bindings old
		  WHERE old.chat_id = lark_chat_bindings.chat_id AND old.object_type = 'requirement'
		    AND old.bind_source = 'auto') + make_interval(months => ?) >= now()`
		args = append(args, r.maxAgeMonths)
	}
	predicate := "bind_source = 'auto'"
	if r.requirementScope != nil {
		predicate = r.requirementScope.bindingPredicate("lark_chat_bindings")
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT DISTINCT BTRIM(chat_id) AS chat_id
FROM lark_chat_bindings
WHERE object_type = 'requirement' AND `+predicate+`
  AND deleted_at IS NULL AND NULLIF(BTRIM(chat_id), '') IS NOT NULL
`+chatFilter+`
ORDER BY chat_id`, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list Abee daily eligible chats: %w", err)
	}
	chatIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		chatIDs = append(chatIDs, row.ChatID)
	}
	return chatIDs, nil
}

func (r *abeeDailyThreadRepository) RecalledMessageIDs(ctx context.Context, environment, appID, chatID string, start, end time.Time) ([]string, error) {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return nil, err
	}
	if start.IsZero() || !start.Before(end) {
		return nil, fmt.Errorf("Abee daily recall window is invalid")
	}
	var rows []struct {
		MessageID string `gorm:"column:message_id"`
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT message_id FROM lark_abee_daily_message_events
WHERE environment = ? AND app_id = ? AND chat_id = ? AND event_type = 'recalled'
  AND event_at >= ? AND event_at < ?
ORDER BY message_id`, strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), start.UTC(), end.UTC()).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list Abee daily recalled messages: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.MessageID)
	}
	return ids, nil
}

// BackfillCursor resumes from contiguous coverage when it reaches the first
// auto-created requirement binding day; the first day includes pre-join messages.
func (r *abeeDailyThreadRepository) BackfillCursor(ctx context.Context, environment, appID, chatID string) (time.Time, error) {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return time.Time{}, err
	}
	var row struct {
		Cursor sql.NullTime `gorm:"column:cursor"`
	}
	predicate := "bind_source = 'auto'"
	if r.requirementScope != nil {
		predicate = r.requirementScope.bindingPredicate("lark_chat_bindings")
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT CASE WHEN c.covered_from <= b.first_day_start THEN c.covered_until
            ELSE b.first_day_start END AS cursor
FROM (SELECT covered_from, covered_until FROM lark_abee_daily_thread_coverage
      WHERE environment = ? AND app_id = ? AND chat_id = ?) AS c
RIGHT JOIN (
    SELECT date_trunc('day', MIN(created_at) AT TIME ZONE 'Asia/Shanghai')
           AT TIME ZONE 'Asia/Shanghai' AS first_day_start FROM lark_chat_bindings
    WHERE chat_id = ? AND object_type = 'requirement'
      AND `+predicate+` AND deleted_at IS NULL
) AS b ON TRUE`, strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), strings.TrimSpace(chatID)).Scan(&row).Error; err != nil {
		return time.Time{}, fmt.Errorf("read Abee daily backfill cursor: %w", err)
	}
	if !row.Cursor.Valid {
		return time.Time{}, fmt.Errorf("Abee daily backfill requires active auto requirement binding")
	}
	return row.Cursor.Time, nil
}

type abeeDailyThreadRepository struct {
	requirementScope *abeeDailyRequirementDebugScope
	db               *gorm.DB
	testChatID       string
	maxAgeMonths     int
}

func NewAbeeDailyThreadRepository(db *gorm.DB) AbeeDailyThreadRepository {
	return &abeeDailyThreadRepository{db: db}
}

func NewAbeeDailyThreadRepositoryForChat(db *gorm.DB, chatID string, maxAgeMonths ...int) AbeeDailyThreadRepository {
	r := &abeeDailyThreadRepository{db: db, testChatID: strings.TrimSpace(chatID)}
	if len(maxAgeMonths) > 0 {
		r.maxAgeMonths = maxAgeMonths[0]
	}
	return r
}

func (r *abeeDailyThreadRepository) KnownThreadIDs(ctx context.Context, environment, appID, chatID string) ([]string, error) {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return nil, err
	}
	var rows []struct {
		ThreadID string `gorm:"column:thread_id"`
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT thread_id FROM lark_abee_daily_threads
WHERE environment = ? AND app_id = ? AND chat_id = ?
ORDER BY thread_id`, strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list Abee daily threads: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ThreadID)
	}
	return ids, nil
}

func (r *abeeDailyThreadRepository) Remember(ctx context.Context, environment, appID, chatID string, threadIDs []string) error {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return err
	}
	unique := make(map[string]bool, len(threadIDs))
	for _, raw := range threadIDs {
		if id := strings.TrimSpace(raw); id != "" {
			unique[id] = true
		}
	}
	ids := make([]string, 0, len(unique))
	for id := range unique {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_daily_threads (environment, app_id, chat_id, thread_id)
VALUES (?, ?, ?, ?)
ON CONFLICT (environment, app_id, chat_id, thread_id) DO NOTHING`,
			strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), id).Error; err != nil {
			return fmt.Errorf("remember Abee daily thread: %w", err)
		}
	}
	return nil
}

func (r *abeeDailyThreadRepository) CoverageReady(ctx context.Context, environment, appID, chatID string, through time.Time) (bool, error) {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return false, err
	}
	if through.IsZero() {
		return false, fmt.Errorf("Abee daily thread coverage time is required")
	}
	var row struct {
		Ready bool `gorm:"column:ready"`
	}
	predicate := "b.bind_source = 'auto'"
	if r.requirementScope != nil {
		predicate = r.requirementScope.bindingPredicate("b")
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT EXISTS (
    SELECT 1 FROM lark_abee_daily_thread_coverage AS c
    WHERE c.environment = ? AND c.app_id = ? AND c.chat_id = ?
      AND c.covered_until >= ?
      AND c.covered_from <= (
          SELECT date_trunc('day', MIN(b.created_at) AT TIME ZONE 'Asia/Shanghai')
                 AT TIME ZONE 'Asia/Shanghai' FROM lark_chat_bindings AS b
          WHERE b.chat_id = ? AND b.object_type = 'requirement'
            AND `+predicate+` AND b.deleted_at IS NULL
      )
) AS ready`, strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), through.UTC(), strings.TrimSpace(chatID)).Scan(&row).Error; err != nil {
		return false, fmt.Errorf("check Abee daily thread coverage: %w", err)
	}
	return row.Ready, nil
}

func (r *abeeDailyThreadRepository) MarkCovered(ctx context.Context, environment, appID, chatID string, start, end time.Time) error {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return err
	}
	if start.IsZero() || !start.Before(end) {
		return fmt.Errorf("Abee daily thread coverage window is invalid")
	}
	result := r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_daily_thread_coverage (environment, app_id, chat_id, covered_from, covered_until)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (environment, app_id, chat_id) DO UPDATE
SET covered_from = LEAST(lark_abee_daily_thread_coverage.covered_from, EXCLUDED.covered_from),
    covered_until = GREATEST(lark_abee_daily_thread_coverage.covered_until, EXCLUDED.covered_until),
    updated_at = now()
WHERE EXCLUDED.covered_from <= lark_abee_daily_thread_coverage.covered_until
  AND EXCLUDED.covered_until >= lark_abee_daily_thread_coverage.covered_from`,
		strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), start.UTC(), end.UTC())
	if result.Error != nil {
		return fmt.Errorf("mark Abee daily thread coverage: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("Abee daily thread coverage has a gap")
	}
	return nil
}

func (r *abeeDailyThreadRepository) validateScope(environment, appID, chatID string) error {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" {
		return fmt.Errorf("Abee daily thread repository requires database, environment, app and chat")
	}
	if r.requirementScope != nil && (environment != r.requirementScope.environment || appID != r.requirementScope.appID) {
		return fmt.Errorf("daily debug thread scope mismatch")
	}
	return nil
}

// Message receive events include replies whose root is outside the chat-history
// window, including the very first reply to a previously unthreaded message.
func (r *abeeDailyThreadRepository) WindowMessageIDs(ctx context.Context, environment, appID, chatID string, start, end time.Time) ([]string, error) {
	if err := r.validateScope(environment, appID, chatID); err != nil {
		return nil, err
	}
	if start.IsZero() || !start.Before(end) {
		return nil, fmt.Errorf("invalid daily message window")
	}
	var rows []struct {
		MessageID string `gorm:"column:message_id"`
	}
	err := r.db.WithContext(ctx).Raw(`SELECT message_id FROM lark_abee_daily_message_index WHERE environment = ? AND app_id = ? AND chat_id = ? AND created_at >= ? AND created_at < ? ORDER BY created_at, message_id`, environment, appID, chatID, start.UTC(), end.UTC()).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.MessageID)
	}
	return ids, nil
}
