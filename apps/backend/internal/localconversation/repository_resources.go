/**
 * @file apps/backend/internal/localconversation/repository_resources.go
 * @module backend/local-conversation
 * @description Execution HTTP 所需 Conversation/Message/Run/Event 私有资源查询与归档、取消操作。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrConversationHasActiveRun = errors.New("conversation has active run")
	ErrRunNotCancellable        = errors.New("run not cancellable")
	ErrProviderLocked           = errors.New("provider locked")
	ErrRunActive                = errors.New("run active")
	ErrInvalidTaskScope         = errors.New("invalid task scope")
)

type CreateConversationInput struct {
	WorkflowStepID                                                      *string
	Workflow                                                            *WorkflowRunContext
	RequestContext                                                      PreparedRequestContext
	InitialContent                                                      *string
	ClientRequestID                                                     string
	UserID, Title                                                       string
	RequirementID, WorkItemID, GatewayID, Provider, Model, WorkspaceRef *string
}

type ConversationPatch struct {
	Title        *string `json:"title"`
	Provider     *string `json:"provider"`
	Model        *string `json:"model"`
	WorkspaceRef *string `json:"workspace_ref"`
}

type StoredEvent struct {
	RunID           string          `json:"run_id"`
	ConversationID  string          `json:"conversation_id"`
	Seq             int64           `json:"seq"`
	EventType       string          `json:"event_type"`
	EventName       string          `json:"event_name"`
	Data            json.RawMessage `json:"data"`
	EmittedAt       time.Time       `json:"emitted_at"`
	ExecutionBootID string          `json:"execution_boot_id"`
}

func (StoredEvent) TableName() string { return "local_conversation_run_events" }

func (r *sqlRepository) CreateConversation(ctx context.Context, input CreateConversationInput) (Conversation, error) {
	if input.InitialContent != nil {
		return r.createWithFirstMessage(ctx, input)
	}
	if input.WorkItemID != nil {
		var scope struct{ RequirementID string }
		if err := r.db.WithContext(ctx).Raw(`SELECT r.id::text AS requirement_id FROM work_items wi JOIN requirements r ON r.id::text=wi.requirement_id AND r.deleted_at IS NULL WHERE wi.id=? AND wi.deleted_at IS NULL`, *input.WorkItemID).Scan(&scope).Error; err != nil {
			return Conversation{}, err
		}
		if scope.RequirementID == "" || (input.RequirementID != nil && *input.RequirementID != scope.RequirementID) {
			return Conversation{}, ErrInvalidTaskScope
		}
		input.RequirementID = &scope.RequirementID
	}
	if input.GatewayID == nil {
		var gateway struct {
			ID                   string
			ProviderCapabilities json.RawMessage
		}
		if err := r.db.WithContext(ctx).Raw(`SELECT id,provider_capabilities FROM local_gateway_devices WHERE user_id=? AND revoked_at IS NULL ORDER BY bound_at DESC LIMIT 1`, input.UserID).Scan(&gateway).Error; err != nil {
			return Conversation{}, err
		}
		if gateway.ID != "" {
			input.GatewayID = &gateway.ID
			if input.Provider == nil {
				var providers []struct {
					Provider  string `json:"provider"`
					Available bool   `json:"available"`
				}
				_ = json.Unmarshal(gateway.ProviderCapabilities, &providers)
				for _, preferred := range []string{"codex", "cursor", "claude"} {
					for _, candidate := range providers {
						if candidate.Provider == preferred && candidate.Available {
							selected := preferred
							input.Provider = &selected
							break
						}
					}
					if input.Provider != nil {
						break
					}
				}
			}
		}
	}
	id, err := newUUIDv7()
	if err != nil {
		return Conversation{}, err
	}
	now := time.Now().UTC()
	title := input.Title
	if title == "" {
		title = "新会话"
	}
	row := Conversation{WorkflowStepID: input.WorkflowStepID, ID: id, UserID: input.UserID, RequirementID: input.RequirementID, WorkItemID: input.WorkItemID, GatewayID: input.GatewayID, Title: title, Provider: input.Provider, WorkspaceRef: input.WorkspaceRef, LastModel: input.Model, Status: "active", StateVersion: 1, CreatedAt: now, UpdatedAt: now}
	return row, r.db.WithContext(ctx).Create(&row).Error
}

// A draft has no database row. Its first send commits the conversation, message
// and Run together. The user-scoped message request ID survives lost responses.
func (r *sqlRepository) createWithFirstMessage(ctx context.Context, input CreateConversationInput) (row Conversation, err error) {
	if uuid.Validate(input.ClientRequestID) != nil || (strings.TrimSpace(*input.InitialContent) == "" && len(input.RequestContext.Images) == 0) {
		return row, errors.New("invalid initial message")
	}
	content := *input.InitialContent
	key := "local-conversation:" + input.UserID + ":" + input.ClientRequestID
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, key).Error; err != nil {
			return err
		}
		repo := &sqlRepository{db: tx, events: r.events}
		var existing Conversation
		err := tx.Table("local_conversations c").Select("c.*").Joins("JOIN local_conversation_messages m ON m.conversation_id=c.id").Where("c.user_id=? AND m.client_request_id=? AND m.role='user'", input.UserID, input.ClientRequestID).Take(&existing).Error
		if err == nil {
			row = existing
			return repo.attachSendReceipt(ctx, &row, input.ClientRequestID)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		input.InitialContent = nil
		row, err = repo.CreateConversation(ctx, input)
		if err != nil {
			return err
		}
		message, run, sendErr := repo.CreateMessageRun(ctx, CreateMessageRunInput{Workflow: input.Workflow, RequestContext: input.RequestContext, ConversationID: row.ID, UserID: input.UserID, ClientRequestID: input.ClientRequestID, Content: content})
		if sendErr == nil {
			row.SendReceipt = &SendReceipt{Message: message, Run: run}
		}
		return sendErr
	})
	return row, err
}

func (r *sqlRepository) ListConversations(ctx context.Context, userID, status string, offset, limit int) ([]Conversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := r.db.WithContext(ctx).Where("user_id = ?", userID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var rows []Conversation
	return rows, query.Order("updated_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error
}

func (r *sqlRepository) PatchConversation(ctx context.Context, userID, conversationID string, patch ConversationPatch) (Conversation, error) {
	var row Conversation
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", conversationID, userID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrConversationNotFound
			}
			return err
		}
		if patch.Provider != nil && row.ProviderLockedAt != nil && (row.Provider == nil || *row.Provider != *patch.Provider) {
			return ErrProviderLocked
		}
		if patch.Model != nil || patch.WorkspaceRef != nil || patch.Provider != nil {
			var count int64
			if err := tx.Model(&Run{}).Where("conversation_id = ? AND status IN ?", conversationID, []RunStatus{RunQueued, RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrRunActive
			}
		}
		updates := map[string]any{"updated_at": time.Now().UTC()}
		if patch.Title != nil {
			updates["title"] = *patch.Title
			updates["state_version"] = gorm.Expr("state_version + 1")
		}
		if patch.Provider != nil {
			updates["provider"] = *patch.Provider
		}
		if patch.Model != nil {
			updates["last_model"] = *patch.Model
		}
		if patch.WorkspaceRef != nil {
			updates["workspace_ref"] = *patch.WorkspaceRef
		}
		result := tx.Model(&Conversation{}).Where("id = ? AND user_id = ?", conversationID, userID).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConversationNotFound
		}
		return tx.Where("id = ? AND user_id = ?", conversationID, userID).Take(&row).Error
	})
	return row, err
}

func (r *sqlRepository) SetConversationArchived(ctx context.Context, userID, conversationID string, archived bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize archive with message creation; enforce ownership before examining runs.
		var conversation Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", conversationID, userID).Take(&conversation).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrConversationNotFound
			}
			return err
		}
		var count int64
		if archived {
			if err := tx.Model(&Run{}).Where("conversation_id = ? AND status IN ?", conversationID, []RunStatus{RunQueued, RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrConversationHasActiveRun
			}
		}
		updates := map[string]any{"status": "active", "archived_at": nil, "updated_at": time.Now().UTC()}
		if archived {
			updates["status"] = "archived"
			updates["archived_at"] = time.Now().UTC()
		}
		result := tx.Model(&Conversation{}).Where("id = ? AND user_id = ?", conversationID, userID).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConversationNotFound
		}
		return nil
	})
}

func (r *sqlRepository) ListMessages(ctx context.Context, userID, conversationID string, offset, limit int) ([]Message, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	var rows []Message
	err := r.db.WithContext(ctx).Table("local_conversation_messages m").Select("m.*").Joins("JOIN local_conversations c ON c.id = m.conversation_id").Where("m.conversation_id = ? AND c.user_id = ?", conversationID, userID).Order("m.created_at ASC, m.id ASC").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, err
}

func (r *sqlRepository) ListRuns(ctx context.Context, userID, conversationID string, offset, limit int) ([]Run, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []Run
	err := r.db.WithContext(ctx).Table("local_conversation_runs r").Select("r.*").Joins("JOIN local_conversations c ON c.id = r.conversation_id").Where("r.conversation_id = ? AND c.user_id = ?", conversationID, userID).Order("r.created_at DESC, r.id DESC").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, err
}

func (r *sqlRepository) GetRun(ctx context.Context, userID, runID string) (Run, error) {
	var row Run
	err := r.db.WithContext(ctx).Table("local_conversation_runs r").Select("r.*").Joins("JOIN local_conversations c ON c.id = r.conversation_id").Where("r.id = ? AND c.user_id = ?", runID, userID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Run{}, ErrConversationNotFound
	}
	return row, err
}

func (r *sqlRepository) ListEvents(ctx context.Context, userID, runID string, afterSeq int64, limit int) ([]StoredEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	if r.events != nil {
		run, err := r.GetRun(ctx, userID, runID)
		if err != nil {
			return nil, err
		}
		return readCommittedEvents(ctx, r.db, r.events, run, afterSeq, limit)
	}
	var rows []StoredEvent
	err := r.db.WithContext(ctx).Table("local_conversation_run_events e").Select("e.*").Joins("JOIN local_conversations c ON c.id = e.conversation_id").Where("e.run_id = ? AND e.seq > ? AND c.user_id = ?", runID, afterSeq, userID).Order("e.seq ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

func (r *sqlRepository) CancelRun(ctx context.Context, userID, runID string) error {
	now := time.Now().UTC()
	result := r.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs r SET status='cancelled', finished_at=?, updated_at=?, state_version=state_version+1 FROM local_conversations c WHERE r.id=? AND r.conversation_id=c.id AND c.user_id=? AND r.status='queued'`, now, now, runID, userID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRunNotCancellable
	}
	return nil
}
