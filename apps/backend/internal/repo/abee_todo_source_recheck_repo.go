package repo

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AbeeTodoSourceRecheck is a durable attempt, not a remote Task creation lease.
type AbeeTodoSourceRecheck struct {
	Environment          string `gorm:"column:environment"`
	AppID                string `gorm:"column:app_id"`
	ChatID               string `gorm:"column:chat_id"`
	SourceMessageID      string `gorm:"column:source_message_id"`
	MembershipGeneration int    `gorm:"column:membership_generation"`
	Revision             int64  `gorm:"column:source_check_revision"`
}
type AbeeTodoSourceRecheckScope struct {
	Environment, AppID string
	ChatIDs            []string
	Interval           time.Duration
	MembershipMaxAge   time.Duration
	Limit              int
}

func (s AbeeTodoSourceRecheckScope) Valid() bool {
	if strings.TrimSpace(s.Environment) == "" || strings.TrimSpace(s.AppID) == "" || s.Interval < 10*time.Second || s.Interval > time.Hour || s.MembershipMaxAge <= 0 || s.MembershipMaxAge > 2*time.Hour || s.Limit < 1 || s.Limit > 50 || (s.Environment == "test" && len(s.ChatIDs) == 0) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range s.ChatIDs {
		if !strings.HasPrefix(id, "oc_") || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// ClaimSourceRechecks rotates failed/crashed attempts as well as successful
// reads. Each attempt is persisted before the external call; a different lease
// holder can resume after the configured interval without re-reading hot rows.
func (r *AbeeTodoRepository) ClaimSourceRechecks(ctx context.Context, s AbeeTodoSourceRecheckScope) ([]AbeeTodoSourceRecheck, error) {
	if r == nil || r.db == nil || !s.Valid() {
		return nil, fmt.Errorf("Abee TODO source recheck requires bounded app scope")
	}
	query := `WITH candidates AS (
 SELECT source.environment,source.app_id,source.chat_id,source.source_message_id,m.generation
 FROM lark_abee_group_todo_sources AS source
 JOIN lark_abee_group_memberships m ON m.environment=source.environment AND m.app_id=source.app_id AND m.chat_id=source.chat_id AND m.state='joined'
 JOIN lark_abee_group_membership_refreshes f ON f.environment=source.environment AND f.app_id=source.app_id
 WHERE source.environment=? AND source.app_id=? AND source.recalled_at IS NULL
 AND (source.source_check_started_at IS NULL OR source.source_check_started_at <= now() - (? * interval '1 second'))
 AND f.refreshed_at BETWEEN now() - (? * interval '1 second') AND now()
 AND EXISTS (SELECT 1 FROM lark_abee_group_todos AS todo
 WHERE todo.environment=source.environment AND todo.app_id=source.app_id
 AND todo.chat_id=source.chat_id AND todo.source_message_id=source.source_message_id
 AND todo.membership_generation=m.generation
 AND todo.status IN ('PENDING','PRECHECKING','PRECHECK_BLOCKED','CREATING','CREATE_UNKNOWN','CREATED','COMPLETED','FULFILLED'))`
	args := []any{s.Environment, s.AppID, s.Interval.Seconds(), s.MembershipMaxAge.Seconds()}
	if len(s.ChatIDs) > 0 {
		query += ` AND source.chat_id IN ?`
		args = append(args, s.ChatIDs)
	}
	query += ` ORDER BY source.source_check_started_at ASC NULLS FIRST,source.created_at,source.chat_id,source.source_message_id
 LIMIT ? FOR UPDATE OF source SKIP LOCKED
 ) UPDATE lark_abee_group_todo_sources AS source
 SET source_check_started_at=now(),source_check_revision=source.source_check_revision+1,source_check_error='SOURCE_CHECK_IN_PROGRESS'
 FROM candidates WHERE source.environment=candidates.environment AND source.app_id=candidates.app_id
 AND source.chat_id=candidates.chat_id AND source.source_message_id=candidates.source_message_id
 RETURNING source.environment,source.app_id,source.chat_id,source.source_message_id,source.source_check_revision,candidates.generation AS membership_generation`
	args = append(args, s.Limit)
	rows := make([]AbeeTodoSourceRecheck, 0)
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("claim Abee TODO source rechecks: %w", err)
	}
	return rows, nil
}

var abeeTodoSourceCheckCode = regexp.MustCompile(`^[A-Z0-9_]{0,64}$`)

func (r *AbeeTodoRepository) FinishSourceRecheck(ctx context.Context, source AbeeTodoSourceRecheck, code string) (bool, error) {
	if r == nil || r.db == nil || source.Environment == "" || source.AppID == "" || source.ChatID == "" || source.SourceMessageID == "" || source.Revision < 1 || !abeeTodoSourceCheckCode.MatchString(code) {
		return false, fmt.Errorf("Abee TODO source result requires exact attempt and stable code")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todo_sources SET source_check_error=? WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND source_check_revision=?`, code, source.Environment, source.AppID, source.ChatID, source.SourceMessageID, source.Revision)
	return result.RowsAffected == 1, result.Error
}

// CancelRecheckedSource shares the membership snapshot's advisory lock so a
// recorded leave/rejoin cannot race the final cancellation decision. It reuses
// the existing source tombstone/state transitions within the same transaction.
func (r *AbeeTodoRepository) CancelRecheckedSource(ctx context.Context, source AbeeTodoSourceRecheck, maxAge time.Duration) (bool, error) {
	if r == nil || r.db == nil || source.Environment == "" || source.AppID == "" || source.ChatID == "" || source.SourceMessageID == "" || source.MembershipGeneration < 1 || maxAge <= 0 || maxAge > 2*time.Hour {
		return false, fmt.Errorf("Abee TODO source cancellation requires current membership scope")
	}
	accepted := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?)::bigint)`, "abee-membership:"+source.Environment+":"+source.AppID).Error; err != nil {
			return err
		}
		status, err := NewAbeeGroupMembershipRepository(tx).Status(ctx, source.Environment, source.AppID, source.ChatID, time.Now(), maxAge)
		if err != nil {
			return err
		}
		if status.State != AbeeGroupJoined || status.Generation != source.MembershipGeneration {
			return nil
		}
		if _, err := NewAbeeTodoRepository(tx).CancelSource(ctx, source.Environment, source.AppID, source.ChatID, source.SourceMessageID); err != nil {
			return err
		}
		accepted = true
		return nil
	})
	return accepted, err
}
