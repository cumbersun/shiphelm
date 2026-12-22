package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// StageTodoStatusSnapshot records the fact set for exactly one live claim.
// It is not a published baseline until the existing job delivery path reaches
// SENT or NO_CHANGE. An existing send intent prevents replacing the facts
// behind a card that may already have left the process.
func (r *abeeDailySummaryJobRepository) StageTodoStatusSnapshot(ctx context.Context, job AbeeDailySummaryJob, raw []byte) error {
	if r == nil || r.db == nil || validateClaimedAbeeDailySummaryJob(job) != nil ||
		strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" || strings.TrimSpace(job.ChatID) == "" ||
		(job.RunKind != "daily" && job.RunKind != "debug") || (job.RunKind == "daily" && job.DebugRunID != "") ||
		(job.RunKind == "debug" && (job.Environment != "test" || strings.TrimSpace(job.DebugRunID) == "")) {
		return fmt.Errorf("valid claimed Abee daily job is required for TODO status stage")
	}
	if _, err := validateAbeeDailyTodoStatusSnapshot(raw); err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs AS j
SET todo_status_snapshot = ?::jsonb, updated_at = now()
WHERE j.id = ?::uuid AND j.environment = ? AND j.app_id = ? AND j.chat_id = ?
  AND j.run_kind = ? AND j.debug_run_id = ? AND j.status = 'CLAIMED'
  AND j.attempt_count = ? AND j.locked_until > now()
  AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id = j.id)`,
		string(raw), job.ID, job.Environment, job.AppID, job.ChatID, job.RunKind, job.DebugRunID, job.AttemptCount)
	if result.Error != nil {
		return fmt.Errorf("stage Abee TODO status snapshot: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("Abee daily claim or send intent changed before TODO status stage")
	}
	return nil
}

// AbeeDailyTodoStatusItem is the comparison state, not a source of truth for
// today's display. Every daily run re-reads Lark before displaying a status.
type AbeeDailyTodoStatusItem struct {
	ItemID string `json:"item_id"`
	Status string `json:"status"`
}

type AbeeDailyTodoStatusSnapshotRepository interface {
	StageTodoStatusSnapshot(context.Context, AbeeDailySummaryJob, []byte) error
	LatestPublishedTodoStatuses(context.Context, AbeeDailySummaryJob) ([]AbeeDailyTodoStatusItem, bool, error)
}

func NewAbeeDailyTodoStatusSnapshotRepository(db *gorm.DB) AbeeDailyTodoStatusSnapshotRepository {
	return &abeeDailySummaryJobRepository{db: db}
}

func validAbeeDailyTodoStatus(status string) bool {
	switch status {
	case "todo", "done", "fulfilled", "cancelled", "cancel_pending", "queued", "unverified":
		return true
	}
	return false
}

func validateAbeeDailyTodoStatusSnapshot(raw []byte) ([]AbeeDailyTodoStatusItem, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var items []AbeeDailyTodoStatusItem
	if err := decoder.Decode(&items); err != nil || items == nil {
		return nil, fmt.Errorf("Abee daily TODO status snapshot must be an array")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("Abee daily TODO status snapshot has trailing data")
	}
	if len(items) > 1000 {
		return nil, fmt.Errorf("Abee daily TODO status snapshot exceeds item budget")
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if _, err := uuid.Parse(item.ItemID); err != nil || seen[item.ItemID] || !validAbeeDailyTodoStatus(item.Status) {
			return nil, fmt.Errorf("Abee daily TODO status snapshot has invalid or duplicate item")
		}
		seen[item.ItemID] = true
	}
	return items, nil
}

func EncodeAbeeDailyTodoStatusSnapshot(items []AbeeDailyTodoStatusItem) ([]byte, error) {
	copyItems := append([]AbeeDailyTodoStatusItem{}, items...)
	sort.Slice(copyItems, func(i, j int) bool { return copyItems[i].ItemID < copyItems[j].ItemID })
	raw, err := json.Marshal(copyItems)
	if err != nil {
		return nil, err
	}
	if _, err := validateAbeeDailyTodoStatusSnapshot(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// LatestPublishedTodoStatuses reads only a confirmed delivery or a confirmed
// no-change job. A missing snapshot after a previously enabled job is a
// deployment gap, not an empty result. Old pre-feature jobs may bootstrap.
func (r *abeeDailySummaryJobRepository) LatestPublishedTodoStatuses(ctx context.Context, job AbeeDailySummaryJob) ([]AbeeDailyTodoStatusItem, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" ||
		strings.TrimSpace(job.ChatID) == "" || job.LocalDate.IsZero() ||
		(job.RunKind == "daily" && job.DebugRunID != "") ||
		(job.RunKind == "debug" && (job.Environment != "test" || strings.TrimSpace(job.DebugRunID) == "" || job.WindowStart.IsZero())) ||
		(job.RunKind != "daily" && job.RunKind != "debug") {
		return nil, false, fmt.Errorf("Abee daily TODO status baseline requires exact job scope")
	}
	query := `FROM lark_abee_daily_summary_jobs WHERE environment = ? AND app_id = ? AND chat_id = ? AND run_kind = ?`
	args := []any{job.Environment, job.AppID, job.ChatID, job.RunKind}
	if job.GroupScope == "unbound" {
		if job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil {
			return nil, false, fmt.Errorf("ordinary task baseline requires generation")
		}
		query += ` AND group_scope='unbound' AND membership_generation=? AND membership_joined_at=?`
		args = append(args, job.MembershipGeneration, job.MembershipJoinedAt.UTC())
	} else {
		query += ` AND group_scope='auto_requirement'`
	}

	if job.RunKind == "daily" {
		query += ` AND local_date < ?::date`
		args = append(args, job.LocalDate.Format("2006-01-02"))
	} else if prefix := dailyRecurringDebugPrefix(job); prefix != "" {
		// Generated daily windows map to the same exact TODO campaign. Use
		// only published preceding windows, never another campaign's state.
		query += ` AND local_date <= ?::date AND debug_run_id = ? || '-' || to_char(window_start AT TIME ZONE 'Asia/Taipei', 'YYYYMMDD-HH24MI') AND window_end <= ?`
		args = append(args, job.LocalDate.Format("2006-01-02"), prefix, job.WindowStart.UTC())
	} else {
		// TODO candidates are scoped to the exact debug run. Reusing a
		// discussion-prefix baseline would require unrelated run items that
		// can never appear in this run's candidate scan.
		query += ` AND local_date = ?::date AND debug_run_id = ? AND window_end <= ?`
		args = append(args, job.LocalDate.Format("2006-01-02"), job.DebugRunID, job.WindowStart.UTC())
	}
	query += ` AND status IN ('SENT', 'NO_CHANGE')`
	order := ` ORDER BY local_date DESC, window_end DESC, id DESC LIMIT 1`
	if job.RunKind == "debug" {
		order = ` ORDER BY window_end DESC, id DESC LIMIT 1`
	}
	var row struct {
		ID       string `gorm:"column:id"`
		Snapshot []byte `gorm:"column:todo_status_snapshot"`
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT id::text AS id, todo_status_snapshot `+query+order, args...).Scan(&row).Error; err != nil {
		return nil, false, fmt.Errorf("load prior Abee TODO status snapshot: %w", err)
	}
	if row.ID == "" {
		return []AbeeDailyTodoStatusItem{}, false, nil
	}
	if len(row.Snapshot) == 0 {
		var count int64
		if err := r.db.WithContext(ctx).Raw(`SELECT count(*) `+query+` AND todo_status_snapshot IS NOT NULL`, args...).Scan(&count).Error; err != nil {
			return nil, false, fmt.Errorf("check Abee TODO status baseline gap: %w", err)
		}
		if count > 0 {
			return nil, false, fmt.Errorf("prior Abee daily job lacks TODO status snapshot after status tracking began")
		}
		return []AbeeDailyTodoStatusItem{}, false, nil
	}
	items, err := validateAbeeDailyTodoStatusSnapshot(row.Snapshot)
	if err != nil {
		return nil, false, err
	}
	return items, true, nil
}
