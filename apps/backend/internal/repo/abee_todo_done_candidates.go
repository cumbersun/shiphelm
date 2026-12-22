package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type AbeeTodoDoneScope struct {
	FormalTestStart, FormalTestEnd time.Time
	AllChats                       bool
	Environment, AppID, DebugRunID string
	ChatIDs                        []string
}
type AbeeTodoDoneSource struct {
	ChatID, MessageID, SnapshotVersion string
	Generation                         int64
	Snapshot                           json.RawMessage
}

func (s AbeeTodoDoneScope) valid() bool {
	if s.Environment != "test" && s.Environment != "pre" && s.Environment != "prod" {
		return false
	}
	formalTest := s.Environment == "test" && s.DebugRunID == "" && !s.FormalTestStart.IsZero() && s.FormalTestEnd.After(s.FormalTestStart) && s.FormalTestEnd.Sub(s.FormalTestStart) <= 144*time.Hour
	if (!s.FormalTestStart.IsZero() || !s.FormalTestEnd.IsZero()) && !formalTest {
		return false
	}
	if s.AppID == "" || (!s.AllChats && len(s.ChatIDs) == 0) || len(s.ChatIDs) > 16 || (!formalTest && (s.Environment == "test") != (s.DebugRunID != "")) {
		return false
	}
	if s.AllChats && ((s.Environment != "prod" && s.Environment != "test") || len(s.ChatIDs) != 0) {
		return false
	}
	seen := map[string]bool{}
	for _, chat := range s.ChatIDs {
		if !strings.HasPrefix(chat, "oc_") || len(chat) <= 3 || chat != strings.TrimSpace(chat) || seen[chat] {
			return false
		}
		seen[chat] = true
	}
	return true
}
func (s AbeeTodoDoneScope) runKind() string {
	if s.Environment == "test" && s.DebugRunID != "" {
		return "debug"
	}
	return "daily"
}

func (r *AbeeTodoRepository) ListDoneSources(ctx context.Context, s AbeeTodoDoneScope, afterChat, afterMessage string, limit int) ([]AbeeTodoDoneSource, error) {
	if r == nil || r.db == nil || !s.valid() || limit < 1 || limit > 16 || (afterChat == "") != (afterMessage == "") {
		return nil, fmt.Errorf("Done sources require bounded exact scope")
	}
	rows := []AbeeTodoDoneSource{}
	err := r.db.WithContext(ctx).Raw(`SELECT rs.chat_id,rs.message_id,rs.snapshot_version,rs.generation,rs.snapshot FROM lark_abee_message_reaction_sources rs WHERE rs.environment=? AND rs.app_id=? AND (? OR rs.chat_id IN ?) AND rs.last_error_code='' AND rs.generation=rs.applied_generation AND rs.checked_at BETWEEN clock_timestamp()-interval '60 seconds' AND clock_timestamp() AND (rs.chat_id,rs.message_id)>(?,?) AND EXISTS (
 SELECT 1 FROM lark_abee_group_todos t
 CROSS JOIN LATERAL jsonb_array_elements(rs.snapshot) declaration
 WHERE t.environment=rs.environment AND t.app_id=rs.app_id AND t.chat_id=rs.chat_id AND t.source_message_id=rs.message_id
 AND t.run_kind=? AND t.debug_run_id=? AND t.status IN ('PENDING','PRECHECKING','PRECHECK_BLOCKED','CREATED','COMPLETED')
 AND declaration->'reaction_type'->>'emoji_type'='DONE' AND declaration->'operator'->>'operator_type'='user'
 AND (t.assignee_open_id=declaration->'operator'->>'operator_id' OR jsonb_exists(t.assignee_open_ids,declaration->'operator'->>'operator_id'))
 AND NOT EXISTS (SELECT 1 FROM lark_abee_group_todo_completion_intents i WHERE i.todo_id=t.id AND
  (i.status IN ('EXECUTING','UNKNOWN') OR (i.source_version=t.source_version AND i.actor_open_id=declaration->'operator'->>'operator_id'
   AND i.reaction_id=declaration->>'reaction_id' AND i.action_time_ms::text=declaration->>'action_time')))
) ORDER BY rs.chat_id,rs.message_id LIMIT ?`, s.Environment, s.AppID, s.AllChats, s.ChatIDs, afterChat, afterMessage, s.runKind(), s.DebugRunID, limit).Scan(&rows).Error
	return rows, err
}
func (r *AbeeTodoRepository) ListDoneSourceItems(ctx context.Context, s AbeeTodoDoneScope, chat, message string) ([]AbeeTodoItem, error) {
	allowed := s.AllChats && strings.HasPrefix(chat, "oc_") && len(chat) > 3 && strings.TrimSpace(chat) == chat
	for _, id := range s.ChatIDs {
		allowed = allowed || id == chat
	}
	if r == nil || r.db == nil || !s.valid() || !allowed || message == "" {
		return nil, fmt.Errorf("Done item source outside exact scope")
	}
	rows := []AbeeTodoItem{}
	err := r.db.WithContext(ctx).Raw(`SELECT *,to_char(due_date,'YYYY-MM-DD') AS due_date FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND run_kind=? AND debug_run_id=? ORDER BY id LIMIT 51`, s.Environment, s.AppID, chat, message, s.runKind(), s.DebugRunID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) > 50 {
		return nil, fmt.Errorf("Done source item budget exceeded")
	}
	return rows, nil
}

type AbeeTodoCompletionReconcileCandidate struct {
	AbeeTodoItem
	IntentID string
}

func (r *AbeeTodoRepository) ListDoneReconciliation(ctx context.Context, s AbeeTodoDoneScope, afterID string, limit int) ([]AbeeTodoCompletionReconcileCandidate, error) {
	if r == nil || r.db == nil || !s.valid() || limit < 1 || limit > 16 {
		return nil, fmt.Errorf("completion reconciliation requires bounded exact scope")
	}
	rows := []AbeeTodoCompletionReconcileCandidate{}
	err := r.db.WithContext(ctx).Raw(`SELECT t.*,to_char(t.due_date,'YYYY-MM-DD') AS due_date,i.id AS intent_id FROM lark_abee_group_todo_completion_intents i JOIN lark_abee_group_todos t ON t.id=i.todo_id AND t.task_guid=i.task_guid AND t.source_version=i.source_version WHERE t.environment=? AND t.app_id=? AND (? OR t.chat_id IN ?) AND t.run_kind=? AND t.debug_run_id=? AND i.status IN ('EXECUTING','UNKNOWN') AND i.attempted_at<? AND i.id::text>? ORDER BY i.id::text LIMIT ?`, s.Environment, s.AppID, s.AllChats, s.ChatIDs, s.runKind(), s.DebugRunID, time.Now().Add(-time.Minute), afterID, limit).Scan(&rows).Error
	return rows, err
}
