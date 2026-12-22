package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// QueryChatCandidates limits expensive live member checks to groups that can
// contribute a TODO page. It is only candidate pruning, never authorization:
// the caller still verifies live actor membership before and after Task reads.
// A current-group query must authenticate its group even if it has no TODOs.
func (r *AbeeTodoRepository) QueryChatCandidates(ctx context.Context, environment, appID string, now time.Time, maxAge time.Duration, maxChats int, currentChatID, actor string) ([]AbeeDailyChatCandidate, bool, error) {
	if r == nil || r.db == nil || environment == "" || appID == "" || now.IsZero() || maxAge <= 0 || maxChats < 1 || maxChats > 64 || !strings.HasPrefix(actor, "ou_") || currentChatID != "" && !strings.HasPrefix(currentChatID, "oc_") {
		return nil, false, fmt.Errorf("Abee TODO inventory requires authenticated bounded scope")
	}
	var row struct {
		Fresh      bool   `gorm:"column:fresh"`
		Candidates string `gorm:"column:candidates"`
	}
	err := r.db.WithContext(ctx).Raw(`WITH fresh AS (
 SELECT refreshed_at FROM lark_abee_group_membership_refreshes
 WHERE environment=? AND app_id=? AND refreshed_at BETWEEN ? AND ?
 ), candidates AS (
 SELECT m.chat_id,m.generation,m.joined_at
 FROM lark_abee_group_memberships m JOIN fresh f ON TRUE
 WHERE m.environment=? AND m.app_id=? AND m.state='joined'
 AND ((? <> '' AND m.chat_id=?) OR (? = '' AND EXISTS (
 SELECT 1 FROM lark_abee_group_todos todo
 WHERE todo.environment=m.environment AND todo.app_id=m.app_id AND todo.chat_id=m.chat_id
 AND todo.membership_generation=m.generation AND todo.recognized_at<?
 AND (todo.run_kind='daily' OR (?='test' AND todo.run_kind='debug'))
 AND (todo.assignee_open_id=? OR todo.assignee_open_ids @> ?::jsonb OR (todo.status IN ('CREATED','COMPLETED') AND todo.task_guid IS NOT NULL))
 ))) ORDER BY m.chat_id LIMIT ?
 ) SELECT EXISTS(SELECT 1 FROM fresh) AS fresh,
 coalesce(jsonb_agg(to_jsonb(candidates) ORDER BY candidates.chat_id),'[]'::jsonb)::text AS candidates FROM candidates`, environment, appID, now.UTC().Add(-maxAge), now.UTC(), environment, appID, currentChatID, currentChatID, currentChatID, now.UTC(), environment, actor, AbeeTodoOwners{actor}, maxChats+1).Scan(&row).Error
	if err != nil {
		return nil, false, fmt.Errorf("read Abee TODO candidate groups: %w", err)
	}
	if !row.Fresh {
		return nil, false, nil
	}
	var groups []AbeeDailyChatCandidate
	if err := json.Unmarshal([]byte(row.Candidates), &groups); err != nil || len(groups) > maxChats {
		return nil, false, fmt.Errorf("Abee TODO group candidates invalid or over budget")
	}
	for _, g := range groups {
		if !strings.HasPrefix(g.ChatID, "oc_") || g.Generation < 1 || g.JoinedAt.IsZero() {
			return nil, false, fmt.Errorf("Abee TODO group candidate membership invalid")
		}
	}
	return groups, true, nil
}
