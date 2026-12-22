package localconversation

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type QueueRepository interface {
	SetQueuePaused(context.Context, string, string, bool) (Conversation, error)
	EditQueuedRun(context.Context, string, string, int64, string, PreparedRequestContext) error
}

func (r *sqlRepository) SetQueuePaused(ctx context.Context, userID, conversationID string, paused bool) (Conversation, error) {
	var conversation Conversation
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND user_id=?", conversationID, userID).Take(&conversation).Error; err != nil {
			return ErrConversationNotFound
		}
		if conversation.Status != "active" {
			return ErrConversationArchived
		}
		if err := tx.Model(&conversation).Updates(map[string]any{"queue_paused": paused, "state_version": gorm.Expr("state_version+1"), "updated_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		return tx.Where("id=?", conversationID).Take(&conversation).Error
	})
	return conversation, err
}

// Lock the run just as dispatch does. A started run or stale editor never overwrites it.
// Position, identity and client request ID remain unchanged.
func (r *sqlRepository) EditQueuedRun(ctx context.Context, userID, runID string, version int64, content string, prepared PreparedRequestContext) error {
	var bound int64
	if err := r.db.WithContext(ctx).Table("local_conversation_runs r").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("r.id=? AND r.user_id=? AND c.workflow_step_id IS NOT NULL", runID, userID).Count(&bound).Error; err != nil {
		return err
	}
	if bound > 0 && prepared.Workflow == nil {
		return ErrWorkflowContextRequired
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var run Run
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND user_id=?", runID, userID).Take(&run).Error; err != nil {
			return ErrConversationNotFound
		}
		if prepared.Workflow != nil && (run.WorkflowInputRevision == nil || *run.WorkflowInputRevision != prepared.Workflow.InputRevision) {
			return ErrWorkflowContextRequired
		}
		if run.Status != RunQueued {
			return ErrRunNotCancellable
		}
		if run.StateVersion != version {
			return ErrStateVersionConflict
		}
		if err := checkCursorRequest(run.Provider, CreateMessageRunInput{RequestContext: prepared}); err != nil {
			return err
		}
		if run.GatewayID != nil {
			if err := CheckPermissionGateway(tx, *run.GatewayID, prepared.Agent, run.Provider); err != nil {
				return err
			}
		}
		for _, image := range prepared.Images {
			if run.GatewayID == nil || image.GatewayID != *run.GatewayID {
				return ErrImageBinding
			}
		}
		skills, _ := json.Marshal(prepared.Skills)
		refs := []protocol.FileRef{}
		for _, image := range prepared.Images {
			image := image
			refs = append(refs, protocol.FileRef{Image: &image})
		}
		images, _ := json.Marshal(refs)
		result := tx.Model(&Run{}).Where("id=? AND status='queued' AND state_version=?", runID, version).Updates(map[string]any{
			"prompt_snapshot": prepared.Prompt, "agent_snapshot": string(jsonOrDefault(prepared.Agent, `{}`)), "skill_refs": string(jsonOrDefault(skills, `[]`)), "file_refs": string(jsonOrDefault(images, `[]`)), "state_version": gorm.Expr("state_version+1"), "updated_at": time.Now().UTC(),
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrStateVersionConflict
		}
		return tx.Model(&Message{}).Where("id=?", run.UserMessageID).Updates(map[string]any{"content": content, "content_meta": string(jsonOrDefault(prepared.Meta, `{}`)), "updated_at": time.Now().UTC()}).Error
	})
}
