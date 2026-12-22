package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
)

// AbeeTodoCandidateReceipt preserves the original quoted action slot across
// inference retries. It carries no Task status or permission to execute.
type AbeeTodoCandidateReceipt struct {
	// MatchItem is loaded from the exact persisted item, never from model output.
	MatchItem           *AbeeTodoItem `json:"-"`
	SupplementSourceIDs []string      `json:"supplement_source_ids,omitempty"`
	SourceMessageID     string        `json:"source_message_id"`
	SourceVersion       string        `json:"source_version"`
	EvidenceQuote       string        `json:"evidence_quote"`
	CandidateHandle     string        `json:"candidate_handle"`
	ItemKey             string        `json:"item_key"`
}

func (r *AbeeTodoRepository) SubmittedCandidateReceipts(ctx context.Context, environment, app, chat, kind, campaign string, generation int, ids []string) (map[string][]AbeeTodoCandidateReceipt, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("candidate receipts require repository")
	}
	return abeeTodoCandidateReceipts(r.db.WithContext(ctx), environment, app, chat, kind, campaign, generation, ids)
}
func abeeTodoCandidateReceipts(db *gorm.DB, environment, app, chat, kind, campaign string, generation int, ids []string) (map[string][]AbeeTodoCandidateReceipt, error) {
	out := map[string][]AbeeTodoCandidateReceipt{}
	if len(ids) == 0 {
		return out, nil
	}
	if environment == "" || app == "" || chat == "" || generation < 1 {
		return nil, fmt.Errorf("candidate receipts require exact scope")
	}
	var rows []struct{ Receipts json.RawMessage }
	err := db.Raw(`SELECT DISTINCT r.resource_partition->'candidate_receipts' AS receipts FROM lark_abee_group_todos t JOIN lark_abee_group_todo_runs r ON r.id=t.run_id WHERE t.environment=? AND t.app_id=? AND t.chat_id=? AND t.membership_generation=? AND t.run_kind=? AND t.debug_run_id=? AND t.source_message_id IN ? AND r.submitted_at IS NOT NULL AND r.resource_partition ? 'candidate_receipts'`, environment, app, chat, generation, kind, campaign, ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, id := range ids {
		allowed[id] = true
	}
	seen := map[string]bool{}
	for _, row := range rows {
		var entries []AbeeTodoCandidateReceipt
		if e := json.Unmarshal(row.Receipts, &entries); e != nil {
			return nil, e
		}
		for _, c := range entries {
			if allowed[c.SourceMessageID] && c.ItemKey != "" && !seen[c.ItemKey] {
				out[c.SourceMessageID] = append(out[c.SourceMessageID], c)
				seen[c.ItemKey] = true
			}
		}
	}
	var persisted []AbeeTodoItem
	if err := db.Raw(`SELECT source_message_id, source_item_key, source_version, assignee_open_id, assignee_open_ids,
 to_char(due_date,'YYYY-MM-DD') AS due_date,due_at,object_type,object_id,object_reference
 FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=? AND membership_generation=?
 AND run_kind=? AND debug_run_id=? AND source_message_id IN ?`, environment, app, chat, generation, kind, campaign, ids).Scan(&persisted).Error; err != nil {
		return nil, err
	}
	for id, entries := range out {
		for i := range entries {
			for j := range persisted {
				item := &persisted[j]
				if item.SourceMessageID == id && item.SourceItemKey == entries[i].ItemKey && item.SourceVersion == entries[i].SourceVersion {
					entries[i].MatchItem = item
				}
			}
		}
		out[id] = entries
	}
	return out, nil
}
func MatchAbeeTodoCandidateReceipt(entries []AbeeTodoCandidateReceipt, version, quote string, wanted ...AbeeTodoItem) (string, error) {
	matches := map[string]AbeeTodoCandidateReceipt{}
	for _, c := range entries {
		if c.SourceVersion == version && c.EvidenceQuote == quote && quote != "" && c.ItemKey != "" {
			matches[c.ItemKey] = c
		}
	}
	if len(matches) == 1 {
		for key := range matches {
			return key, nil
		}
	}
	if len(matches) < 2 || len(wanted) != 1 {
		return "", ErrAbeeTodoSourceReconciliation
	}
	key := ""
	for candidateKey, c := range matches {
		// An unmaterialized/deferred slot cannot safely be eliminated.
		if c.MatchItem == nil {
			return "", ErrAbeeTodoSourceReconciliation
		}
		old, want := *c.MatchItem, wanted[0]
		if SameAbeeTodoOwners(old, want) && old.DueDate == want.DueDate && abeeTodoSameDeadline(old.DueAt, want.DueAt) &&
			old.ObjectType == want.ObjectType && old.ObjectID == want.ObjectID && old.ObjectReference == want.ObjectReference {
			if key != "" {
				return "", ErrAbeeTodoSourceReconciliation
			}
			key = candidateKey
		}
	}
	if key == "" {
		return "", ErrAbeeTodoSourceReconciliation
	}
	return key, nil
}

// Local submission receipts prevent a retry from proposing the same action
// under another source message. They are not a fresh remote Task-status read.
type AbeeTodoSubmittedAction struct {
	AssigneeOpenIDs AbeeTodoOwners `json:"assignee_open_ids,omitempty" gorm:"column:assignee_open_ids;type:jsonb"`
	ItemID          string         `json:"item_id"`
	SourceMessageID string         `json:"source_handle"`
	SourceVersion   string         `json:"source_version"`
	Summary         string         `json:"action"`
	AssigneeOpenID  string         `json:"assignee_open_id"`
	LocalStatus     string         `json:"local_intent_status" gorm:"column:status"`
}

func (r *AbeeTodoRepository) SubmittedSourceActions(ctx context.Context, environment, app, chat, kind, campaign string, generation int, ids []string) ([]AbeeTodoSubmittedAction, error) {
	if r == nil || r.db == nil || environment == "" || app == "" || chat == "" || generation < 1 {
		return nil, fmt.Errorf("submitted actions require exact scope")
	}
	var rows []AbeeTodoSubmittedAction
	if len(ids) == 0 {
		return rows, nil
	}
	err := r.db.WithContext(ctx).Raw(`SELECT id AS item_id,source_message_id,source_version,summary,assignee_open_id,assignee_open_ids,status FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=? AND membership_generation=? AND run_kind=? AND debug_run_id=? AND source_message_id IN ? ORDER BY recognized_at,id`, environment, app, chat, generation, kind, campaign, ids).Scan(&rows).Error
	return rows, err
}
