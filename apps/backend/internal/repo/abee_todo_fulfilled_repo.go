package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gorm.io/gorm"
)

// AbeeTodoDoneProof is supplied only after fresh source/version and joined-bot
// generation checks. The database independently fences the item and reaction set.
type AbeeTodoDoneProof struct {
	Item               AbeeTodoItem
	Reaction           larkopenapi.MessageReaction
	Reactions          []larkopenapi.MessageReaction
	ReactionGeneration int64
	SnapshotVersion    string
	VerifiedAt         time.Time
	NotAfter           time.Time
}

// FulfillBeforeCreate never touches Lark. A concurrent create promotion, recall,
// reaction removal or another item for the same owner makes the CAS fail closed.
// Lock order is source -> TODO -> reaction; no network call occurs under locks.
func (r *AbeeTodoRepository) FulfillBeforeCreate(ctx context.Context, p AbeeTodoDoneProof) (bool, error) {
	return r.withDoneEvidence(ctx, p, false, func(tx *gorm.DB, ms int64) (bool, error) {
		item := p.Item
		if err := tx.Exec(`INSERT INTO lark_abee_group_todo_done_evidence(todo_id,source_version,actor_open_id,reaction_id,action_time_ms,snapshot_version,reaction_generation) VALUES (?::uuid,?,?,?,?,?,?)`, item.ID, item.SourceVersion, p.Reaction.Operator.OperatorID, p.Reaction.ReactionID, ms, p.SnapshotVersion, p.ReactionGeneration).Error; err != nil {
			return false, err
		}
		result := tx.Exec(`UPDATE lark_abee_group_todos SET status='FULFILLED',fulfilled_at=to_timestamp(?::double precision/1000),locked_until=NULL,last_error_code='',revision=revision+1,updated_at=now() WHERE id=?::uuid AND revision=?`, ms, item.ID, item.Revision)
		return result.RowsAffected == 1, result.Error
	})
}

func (r *AbeeTodoRepository) withDoneEvidence(ctx context.Context, p AbeeTodoDoneProof, remote bool, apply func(*gorm.DB, int64) (bool, error)) (bool, error) {
	item, reaction := p.Item, p.Reaction
	ms, err := strconv.ParseInt(reaction.ActionTime, 10, 64)
	if r == nil || r.db == nil || !validAbeeTodoScope(item) || item.ID == "" || item.Revision < 0 || ms <= 0 || err != nil || reaction.ReactionID == "" || reaction.Operator.OperatorType != "user" || !item.HasOwner(reaction.Operator.OperatorID) || reaction.ReactionType.EmojiType != "DONE" || p.ReactionGeneration < 1 || len(p.SnapshotVersion) != 64 || p.VerifiedAt.IsZero() || ms > p.VerifiedAt.UnixMilli() {
		return false, fmt.Errorf("invalid Done proof")
	}
	var notAfter *time.Time
	if !p.NotAfter.IsZero() {
		value := p.NotAfter.UTC()
		notAfter = &value
	}
	var applied bool
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var source struct{ RecalledAt *time.Time }
		result := tx.Raw(`SELECT recalled_at FROM lark_abee_group_todo_sources WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? FOR UPDATE`, item.Environment, item.AppID, item.ChatID, item.SourceMessageID).Scan(&source)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || source.RecalledAt != nil {
			return nil
		}
		var locked AbeeTodoItem
		result = tx.Raw(`SELECT id,assignee_open_id,assignee_open_ids FROM lark_abee_group_todos WHERE id=?::uuid AND environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND source_version=? AND membership_generation=? AND assignee_open_id=? AND revision=? AND ((? AND status IN ('CREATED','COMPLETED') AND task_guid=?) OR (NOT ? AND status IN ('PENDING','PRECHECKING','PRECHECK_BLOCKED') AND task_guid IS NULL)) FOR UPDATE`, item.ID, item.Environment, item.AppID, item.ChatID, item.SourceMessageID, item.SourceVersion, item.MembershipGeneration, item.AssigneeOpenID, item.Revision, remote, item.TaskGUID, remote).Scan(&locked)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || !SameAbeeTodoOwners(item, locked) {
			return nil
		}
		var proof struct {
			Valid    bool
			Snapshot string
		}
		result = tx.Raw(`SELECT ((?::timestamptz IS NULL OR clock_timestamp()<?::timestamptz) AND generation=? AND applied_generation=generation AND snapshot_version=? AND last_error_code='' AND checked_at>=clock_timestamp()-interval '60 seconds' AND checked_at<=clock_timestamp() AND ?::timestamptz>=clock_timestamp()-interval '60 seconds' AND ?::timestamptz<=clock_timestamp() AND EXISTS (SELECT 1 FROM jsonb_array_elements(snapshot) AS reaction WHERE reaction->>'reaction_id'=? AND reaction->>'action_time'=? AND reaction->'operator'->>'operator_id'=? AND reaction->'operator'->>'operator_type'='user' AND reaction->'reaction_type'->>'emoji_type'='DONE')) AS valid, snapshot::text AS snapshot FROM lark_abee_message_reaction_sources WHERE environment=? AND app_id=? AND chat_id=? AND message_id=? FOR UPDATE`, notAfter, notAfter, p.ReactionGeneration, p.SnapshotVersion, p.VerifiedAt, p.VerifiedAt, reaction.ReactionID, reaction.ActionTime, reaction.Operator.OperatorID, item.Environment, item.AppID, item.ChatID, item.SourceMessageID).Scan(&proof)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || !proof.Valid {
			return nil
		}
		var current []larkopenapi.MessageReaction
		if json.Unmarshal([]byte(proof.Snapshot), &current) != nil {
			return fmt.Errorf("invalid durable Done snapshot")
		}
		all, ok := AbeeTodoOwnerDone(item, current)
		if !ok || all[len(all)-1].ReactionID != reaction.ReactionID {
			return nil
		}
		if len(item.OwnerIDs()) > 1 {
			expected, ok := AbeeTodoOwnerDone(item, p.Reactions)
			if !ok {
				return nil
			}
			a, _ := json.Marshal(all)
			b, _ := json.Marshal(expected)
			if string(a) != string(b) {
				return nil
			}
		}
		// Enqueue takes the source lock too, so sibling cardinality cannot change
		// between this check and committing the local fulfillment.
		for _, owner := range item.OwnerIDs() {
			var count int64
			if err := tx.Raw(`SELECT count(*) FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND run_kind=? AND debug_run_id=? AND (assignee_open_id=? OR assignee_open_ids @> ?::jsonb)`, item.Environment, item.AppID, item.ChatID, item.SourceMessageID, item.RunKind, item.DebugRunID, owner, AbeeTodoOwners{owner}).Scan(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return nil
			}
		}
		var err error
		applied, err = apply(tx, ms)
		if err == nil && applied && len(item.OwnerIDs()) > 1 {
			raw, _ := json.Marshal(all)
			err = tx.Exec(`INSERT INTO lark_abee_group_todo_owner_done_evidence(todo_id,source_version,snapshot_version,owner_ids,reactions) VALUES (?::uuid,?,?,?::jsonb,?::jsonb) ON CONFLICT DO NOTHING`, item.ID, item.SourceVersion, p.SnapshotVersion, AbeeTodoOwners(item.OwnerIDs()), string(raw)).Error
		}
		return err
	})
	return applied, err
}
