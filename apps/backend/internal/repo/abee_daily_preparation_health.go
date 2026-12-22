package repo

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
)

type AbeeDailyPreparationFailure struct {
	ChatID string
	JobID  string
	Code   string
}
type AbeeDailyPreparationHealthRepository struct {
	db                         *gorm.DB
	environment, appID, chatID string
	maxAgeMonths               int
}

func NewAbeeDailyPreparationHealthRepository(db *gorm.DB, environment, appID, chatID string, maxAgeMonths int) *AbeeDailyPreparationHealthRepository {
	return &AbeeDailyPreparationHealthRepository{db: db, environment: environment, appID: appID, chatID: chatID, maxAgeMonths: maxAgeMonths}
}
func (r *AbeeDailyPreparationHealthRepository) valid(start, end, deadline time.Time) bool {
	return r != nil && r.db != nil && strings.TrimSpace(r.environment) != "" && strings.TrimSpace(r.appID) != "" && !start.IsZero() && start.Before(end) && !deadline.Before(end) && r.maxAgeMonths >= 0 && r.maxAgeMonths <= 12
}

// AutoFailures is an observation only: a missing row must never trigger a late
// enqueue, and an incomplete draft must not be relabeled as a healthy wait.
func (r *AbeeDailyPreparationHealthRepository) AutoFailures(ctx context.Context, start, end, deadline time.Time) ([]AbeeDailyPreparationFailure, error) {
	if !r.valid(start, end, deadline) {
		return nil, fmt.Errorf("invalid daily preparation health scope")
	}
	eligible := `SELECT b.chat_id FROM lark_chat_bindings b WHERE b.object_type='requirement' AND b.bind_source='auto' AND b.deleted_at IS NULL AND NULLIF(BTRIM(b.chat_id),'') IS NOT NULL`
	args := []any{}
	if r.chatID != "" {
		eligible += ` AND b.chat_id=?`
		args = append(args, r.chatID)
	}
	eligible += ` GROUP BY b.chat_id HAVING date_trunc('day',MIN(b.created_at) AT TIME ZONE 'Asia/Shanghai') AT TIME ZONE 'Asia/Shanghai'<=?`
	args = append(args, start.UTC())
	if r.maxAgeMonths > 0 {
		eligible += ` AND (SELECT MIN(old.created_at) FROM lark_chat_bindings old WHERE old.chat_id=b.chat_id AND old.object_type='requirement' AND old.bind_source='auto')+make_interval(months=>?)>=?`
		args = append(args, r.maxAgeMonths, deadline.UTC())
	}
	query := `WITH expected AS (` + eligible + `) SELECT e.chat_id,coalesce(j.id::text,'') AS job_id,CASE WHEN j.id IS NULL THEN 'DAILY_JOB_MISSING' WHEN j.draft_ready_at IS NULL THEN 'DAILY_DRAFT_NOT_READY' ELSE 'DAILY_DRAFT_LATE' END AS code FROM expected e LEFT JOIN lark_abee_daily_summary_jobs j ON j.environment=? AND j.app_id=? AND j.chat_id=e.chat_id AND j.run_kind='daily' AND j.debug_run_id='' AND j.group_scope='auto_requirement' AND j.window_start=? AND j.window_end=? WHERE j.id IS NULL OR j.draft_ready_at IS NULL OR j.draft_ready_at>? ORDER BY e.chat_id`
	args = append(args, r.environment, r.appID, start.UTC(), end.UTC(), deadline.UTC())
	var out []AbeeDailyPreparationFailure
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("daily preparation health read failed")
	}
	return out, nil
}

// The caller supplies a fresh, qualified ordinary candidate from its existing
// membership inventory. Never inspect other chats or an earlier join generation.
func (r *AbeeDailyPreparationHealthRepository) OrdinaryFailures(ctx context.Context, c AbeeDailyChatCandidate, start, end, deadline time.Time) ([]AbeeDailyPreparationFailure, error) {
	if !r.valid(start, end, deadline) || r.chatID == "" || c.ChatID != r.chatID || c.Scope != "unbound" || c.Generation < 1 || c.JoinedAt.IsZero() || !c.JoinedAt.Before(end) {
		return nil, fmt.Errorf("invalid ordinary preparation health scope")
	}
	var out []AbeeDailyPreparationFailure
	err := r.db.WithContext(ctx).Raw(`SELECT ? AS chat_id,coalesce(j.id::text,'') AS job_id,CASE WHEN j.id IS NULL THEN 'DAILY_JOB_MISSING' WHEN j.draft_ready_at IS NULL THEN 'DAILY_DRAFT_NOT_READY' ELSE 'DAILY_DRAFT_LATE' END AS code FROM (SELECT 1) expected LEFT JOIN lark_abee_daily_summary_jobs j ON j.environment=? AND j.app_id=? AND j.chat_id=? AND j.run_kind='daily' AND j.debug_run_id='' AND j.group_scope='unbound' AND j.membership_generation=? AND j.membership_joined_at=? AND j.window_start=? AND j.window_end=? WHERE j.id IS NULL OR j.draft_ready_at IS NULL OR j.draft_ready_at>?`, c.ChatID, r.environment, r.appID, c.ChatID, c.Generation, c.JoinedAt.UTC(), start.UTC(), end.UTC(), deadline.UTC()).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("ordinary preparation health read failed")
	}
	return out, nil
}
