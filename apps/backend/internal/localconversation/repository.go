/**
 * @file apps/backend/internal/localconversation/repository.go
 * @module backend/local-conversation
 * @description PostgreSQL Conversation/Message/Run 私有仓储，提供原子 Message+Run 创建和 state_version CAS 转换。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrWorkflowContextRequired = errors.New("workflow context required")
	ErrRepositoryNotConfigured = errors.New("local conversation repository not configured")
	ErrConversationNotFound    = errors.New("local conversation not found")
	ErrConversationArchived    = errors.New("local conversation archived")
	ErrProviderNotConnected    = errors.New("local conversation provider not connected")
	ErrGatewayBindingExpired   = errors.New("conversation gateway binding expired")
	ErrGatewayOffline          = errors.New("conversation gateway offline")
	ErrProviderUnavailable     = errors.New("conversation provider unavailable")
	ErrStateVersionConflict    = errors.New("local conversation state version conflict")
	ErrEventPayloadConflict    = errors.New("local conversation event payload conflict")
	ErrExecutionBootMismatch   = errors.New("local conversation execution boot mismatch")
)

type SendReceipt struct {
	Message Message `json:"message"`
	Run     Run     `json:"run"`
}

type Conversation struct {
	SendReceipt              *SendReceipt `gorm:"-" json:"send_receipt,omitempty"`
	WorkflowStepID           *string      `json:"workflow_step_id,omitempty"`
	QueuePaused              bool         `gorm:"column:queue_paused" json:"queue_paused"`
	ID                       string       `gorm:"column:id" json:"id"`
	UserID                   string       `gorm:"column:user_id" json:"user_id"`
	RequirementID            *string      `gorm:"column:requirement_id" json:"requirement_id,omitempty"`
	WorkItemID               *string      `gorm:"column:work_item_id" json:"work_item_id,omitempty"`
	GatewayID                *string      `gorm:"column:gateway_id" json:"gateway_id,omitempty"`
	Title                    string       `gorm:"column:title" json:"title"`
	Provider                 *string      `gorm:"column:provider" json:"provider,omitempty"`
	ProviderLockedAt         *time.Time   `gorm:"column:provider_locked_at" json:"provider_locked_at,omitempty"`
	CurrentProviderSessionID *string      `gorm:"column:current_provider_session_id" json:"current_provider_session_id,omitempty"`
	WorkspaceRef             *string      `gorm:"column:workspace_ref" json:"workspace_ref,omitempty"`
	LastModel                *string      `gorm:"column:last_model" json:"last_model,omitempty"`
	Status                   string       `gorm:"column:status" json:"status"`
	StateVersion             int64        `gorm:"column:state_version" json:"state_version"`
	ArchivedAt               *time.Time   `gorm:"column:archived_at" json:"archived_at,omitempty"`
	CreatedAt                time.Time    `gorm:"column:created_at" json:"created_at"`
	UpdatedAt                time.Time    `gorm:"column:updated_at" json:"updated_at"`
}

func (Conversation) TableName() string { return "local_conversations" }

type Message struct {
	ID              string          `gorm:"column:id" json:"id"`
	ConversationID  string          `gorm:"column:conversation_id" json:"conversation_id"`
	RunID           *string         `gorm:"column:run_id" json:"run_id,omitempty"`
	Role            string          `gorm:"column:role" json:"role"`
	Content         string          `gorm:"column:content" json:"content"`
	ContentMeta     json.RawMessage `gorm:"column:content_meta" json:"content_meta"`
	ClientRequestID *string         `gorm:"column:client_request_id" json:"client_request_id,omitempty"`
	CreatedAt       time.Time       `gorm:"column:created_at" json:"created_at"`
	UpdatedAt       time.Time       `gorm:"column:updated_at" json:"updated_at"`
}

func (Message) TableName() string { return "local_conversation_messages" }

type Run struct {
	DispatchRetryCount       int             `gorm:"column:dispatch_retry_count" json:"dispatch_retry_count"`
	NextDispatchAt           *time.Time      `gorm:"column:next_dispatch_at" json:"next_dispatch_at,omitempty"`
	WorkflowInputRevision    *int64          `json:"workflow_input_revision,omitempty"`
	WorkflowRequestSequence  *int64          `json:"workflow_request_sequence,omitempty"`
	WorkflowProjectionStatus *string         `json:"workflow_projection_status,omitempty"`
	WorkflowProjectionError  *string         `json:"workflow_projection_error,omitempty"`
	ID                       string          `gorm:"column:id" json:"id"`
	ConversationID           string          `gorm:"column:conversation_id" json:"conversation_id"`
	UserID                   string          `gorm:"column:user_id" json:"user_id"`
	UserMessageID            string          `gorm:"column:user_message_id" json:"user_message_id"`
	AssistantMessageID       *string         `gorm:"column:assistant_message_id" json:"assistant_message_id,omitempty"`
	GatewayID                *string         `gorm:"column:gateway_id" json:"gateway_id,omitempty"`
	Provider                 string          `gorm:"column:provider" json:"provider"`
	Model                    *string         `gorm:"column:model" json:"model"`
	ProviderSessionIDBefore  *string         `gorm:"column:provider_session_id_before" json:"provider_session_id_before,omitempty"`
	ProviderSessionIDAfter   *string         `gorm:"column:provider_session_id_after" json:"provider_session_id_after,omitempty"`
	AcceptedBootID           *string         `gorm:"column:accepted_boot_id" json:"accepted_boot_id,omitempty"`
	WorkspaceRef             *string         `gorm:"column:workspace_ref" json:"workspace_ref,omitempty"`
	AgentSnapshot            json.RawMessage `gorm:"column:agent_snapshot" json:"agent_snapshot"`
	SkillRefs                json.RawMessage `gorm:"column:skill_refs" json:"skill_refs"`
	LocalSkillRefs           json.RawMessage `gorm:"column:local_skill_refs" json:"local_skill_refs"`
	FileRefs                 json.RawMessage `gorm:"column:file_refs" json:"file_refs"`
	PromptSnapshot           string          `gorm:"column:prompt_snapshot" json:"prompt_snapshot"`
	Status                   RunStatus       `gorm:"column:status" json:"status"`
	StatusReasonCode         *string         `gorm:"column:status_reason_code" json:"status_reason_code"`
	StatusReasonMessage      *string         `gorm:"column:status_reason_message" json:"status_reason_message"`
	FinalText                *string         `gorm:"column:final_text" json:"final_text"`
	StartedAt                *time.Time      `gorm:"column:started_at" json:"started_at,omitempty"`
	FinishedAt               *time.Time      `gorm:"column:finished_at" json:"finished_at,omitempty"`
	DispatchVersion          int             `gorm:"column:dispatch_version" json:"dispatch_version"`
	DispatchRequestID        *string         `gorm:"column:dispatch_request_id" json:"dispatch_request_id,omitempty"`
	StateVersion             int64           `gorm:"column:state_version" json:"state_version"`
	PersistedThroughSeq      int64           `gorm:"column:persisted_through_seq" json:"persisted_through_seq"`
	DispatchedAt             *time.Time      `gorm:"column:dispatched_at" json:"dispatched_at,omitempty"`
	CreatedAt                time.Time       `gorm:"column:created_at" json:"created_at"`
	UpdatedAt                time.Time       `gorm:"column:updated_at" json:"updated_at"`
}

func (Run) TableName() string { return "local_conversation_runs" }

type WorkflowRunContext struct {
	StepID        string
	InputRevision int64
}
type CreateMessageRunInput struct {
	Workflow        *WorkflowRunContext
	RequestContext  PreparedRequestContext
	ConversationID  string
	UserID          string
	ClientRequestID string
	Content         string
	Provider        string
	Model           *string
	WorkspaceRef    *string
	AgentSnapshot   json.RawMessage
	SkillRefs       json.RawMessage
	LocalSkillRefs  json.RawMessage
	FileRefs        json.RawMessage
}

type TransitionMetadata struct {
	ReasonCode        string
	ReasonMessage     string
	GatewayID         string
	DispatchRequestID string
	AcceptedBootID    string
}

type Repository interface {
	CreateConversation(ctx context.Context, input CreateConversationInput) (Conversation, error)
	ListConversations(ctx context.Context, userID, status string, offset, limit int) ([]Conversation, error)
	GetConversation(ctx context.Context, userID, conversationID string) (Conversation, error)
	PatchConversation(ctx context.Context, userID, conversationID string, patch ConversationPatch) (Conversation, error)
	SetConversationArchived(ctx context.Context, userID, conversationID string, archived bool) error
	CreateMessageRun(ctx context.Context, input CreateMessageRunInput) (Message, Run, error)
	ListMessages(ctx context.Context, userID, conversationID string, offset, limit int) ([]Message, error)
	ListRuns(ctx context.Context, userID, conversationID string, offset, limit int) ([]Run, error)
	GetRun(ctx context.Context, userID, runID string) (Run, error)
	ListEvents(ctx context.Context, userID, runID string, afterSeq int64, limit int) ([]StoredEvent, error)
	CancelRun(ctx context.Context, userID, runID string) error
	TransitionRun(ctx context.Context, runID string, from, to RunStatus, stateVersion int64, metadata TransitionMetadata) error
	PersistEventBatch(ctx context.Context, gatewayID, runID string, events []protocol.RunEvent) (EventBatchACK, error)
	DeleteExpiredEvents(ctx context.Context, before time.Time, limit int) (int64, error)
}

type EventBatchACK struct {
	PersistedThroughSeq int64
	Status              RunStatus
}

type sqlRepository struct {
	db     *gorm.DB
	events EventStore
}

func NewRepository(db *gorm.DB, stores ...EventStore) Repository {
	if db == nil {
		return nil
	}
	r := &sqlRepository{db: db}
	if len(stores) > 0 {
		r.events = stores[0]
	}
	return r
}

func (r *sqlRepository) GetConversation(ctx context.Context, userID, conversationID string) (Conversation, error) {
	if r == nil || r.db == nil {
		return Conversation{}, ErrRepositoryNotConfigured
	}
	var conversation Conversation
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", conversationID, userID).Take(&conversation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Conversation{}, ErrConversationNotFound
	}
	return conversation, err
}

func (r *sqlRepository) CreateMessageRun(ctx context.Context, input CreateMessageRunInput) (Message, Run, error) {
	if r == nil || r.db == nil {
		return Message{}, Run{}, ErrRepositoryNotConfigured
	}
	var message Message
	var run Run
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conversation Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", input.ConversationID, input.UserID).
			Take(&conversation).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrConversationNotFound
			}
			return err
		}
		if conversation.Status != "active" {
			return ErrConversationArchived
		}
		provider := input.Provider
		if provider == "" && conversation.Provider != nil {
			provider = *conversation.Provider
		}
		if provider == "" {
			return ErrProviderNotConnected
		}
		if input.ClientRequestID != "" {
			var existingMessage Message
			err := tx.Where("conversation_id = ? AND client_request_id = ? AND role = ?", input.ConversationID, input.ClientRequestID, "user").Take(&existingMessage).Error
			if err == nil {
				if existingMessage.RunID == nil || *existingMessage.RunID == "" {
					return fmt.Errorf("idempotent message %s has no run", existingMessage.ID)
				}
				var existingRun Run
				if err := tx.Where("id = ?", *existingMessage.RunID).Take(&existingRun).Error; err != nil {
					return err
				}
				message, run = existingMessage, existingRun
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if conversation.WorkflowStepID != nil && (input.Workflow == nil || input.Workflow.StepID != *conversation.WorkflowStepID) {
			return ErrWorkflowContextRequired
		}
		if conversation.WorkflowStepID == nil && input.Workflow != nil {
			return ErrWorkflowContextRequired
		}
		if conversation.GatewayID == nil {
			// A conversation may be created before the user installs their Gateway.
			// Never silently switch an already bound conversation to another device.
			var device struct{ ID string }
			if err := tx.Raw(`SELECT id FROM local_gateway_devices WHERE user_id=? AND revoked_at IS NULL ORDER BY bound_at DESC LIMIT 1`, input.UserID).Scan(&device).Error; err != nil {
				return err
			}
			if device.ID == "" {
				return ErrProviderNotConnected
			}
			conversation.GatewayID = &device.ID
			if err := tx.Model(&Conversation{}).Where("id = ? AND user_id = ?", input.ConversationID, input.UserID).Update("gateway_id", device.ID).Error; err != nil {
				return err
			}
		}
		if input.Model != nil || input.WorkspaceRef != nil || (input.Provider != "" && conversation.Provider != nil && input.Provider != *conversation.Provider) {
			var count int64
			if err := tx.Model(&Run{}).Where("conversation_id = ? AND status IN ?", input.ConversationID, []RunStatus{RunQueued, RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrRunActive
			}
		}
		if conversation.ProviderLockedAt != nil && conversation.Provider != nil && provider != *conversation.Provider {
			return ErrProviderLocked
		}
		var available int64
		if err := tx.Raw(`SELECT count(*) FROM local_gateway_devices WHERE id=? AND user_id=? AND revoked_at IS NULL AND last_seen_at>? AND capabilities @> '["conversation_ws_v1"]'::jsonb`, *conversation.GatewayID, input.UserID, time.Now().UTC().Add(-60*time.Second)).Scan(&available).Error; err != nil {
			return err
		}
		if available != 1 {
			var state struct{ Valid, Online bool }
			if err := tx.Raw(`SELECT revoked_at IS NULL AS valid, COALESCE(last_seen_at>?,false) AS online FROM local_gateway_devices WHERE id=? AND user_id=?`, time.Now().UTC().Add(-60*time.Second), *conversation.GatewayID, input.UserID).Scan(&state).Error; err != nil {
				return err
			}
			if !state.Valid {
				return ErrGatewayBindingExpired
			}
			if !state.Online {
				return ErrGatewayOffline
			}
			return ErrProviderUnavailable
		}
		if err := checkCursorRequest(provider, input); err != nil {
			return err
		}
		if err := CheckPermissionGateway(tx, *conversation.GatewayID, input.RequestContext.Agent, provider); err != nil {
			return err
		}
		if len(input.RequestContext.Images) > 0 {
			refs := []protocol.FileRef{}
			for _, image := range input.RequestContext.Images {
				if image.Validate() != nil || image.GatewayID != *conversation.GatewayID {
					return ErrImageBinding
				}
				refs = append(refs, protocol.FileRef{Image: &image})
			}
			input.FileRefs, _ = json.Marshal(refs)
		}

		// Failure/stop pauses successors. An explicit new send into an empty
		// queue starts a new attempt; never implicitly release existing work.
		// The conversation lock serializes this decision with sends and pauses.
		if conversation.QueuePaused {
			var pending int64
			if err := tx.Model(&Run{}).Where("conversation_id = ? AND status IN ?", input.ConversationID, []RunStatus{RunQueued, RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping}).Count(&pending).Error; err != nil {
				return err
			}
			if pending == 0 {
				if err := tx.Model(&conversation).Updates(map[string]any{"queue_paused": false, "state_version": gorm.Expr("state_version+1")}).Error; err != nil {
					return err
				}
			}
		}

		now := time.Now().UTC()
		messageID, err := newUUIDv7()
		if err != nil {
			return err
		}
		runID, err := newUUIDv7()
		if err != nil {
			return err
		}
		message = Message{ID: messageID, ConversationID: input.ConversationID, RunID: &runID, Role: "user", Content: input.Content, ContentMeta: json.RawMessage(`{}`), ClientRequestID: &input.ClientRequestID, CreatedAt: now, UpdatedAt: now}
		if err := tx.Exec(`INSERT INTO "local_conversation_messages"
            (id, conversation_id, run_id, role, content, content_meta, client_request_id, created_at, updated_at)
            VALUES (?, ?, NULL, 'user', ?, '{}'::jsonb, ?, ?, ?)`,
			message.ID, message.ConversationID, message.Content, input.ClientRequestID, now, now).Error; err != nil {
			return err
		}

		workspaceRef := input.WorkspaceRef
		if len(input.RequestContext.Meta) > 0 && string(input.RequestContext.Meta) != "{}" {
			message.ContentMeta = input.RequestContext.Meta
			if err := tx.Exec(`UPDATE local_conversation_messages SET content_meta=?::jsonb WHERE id=?`, string(message.ContentMeta), message.ID).Error; err != nil {
				return err
			}
		}
		prompt := input.Content
		if input.RequestContext.Prompt != "" {
			prompt = input.RequestContext.Prompt
		}
		if len(input.RequestContext.Agent) > 0 {
			input.AgentSnapshot = input.RequestContext.Agent
		}
		if len(input.RequestContext.Skills) > 0 {
			input.SkillRefs, _ = json.Marshal(input.RequestContext.Skills)
		}
		if workspaceRef == nil {
			workspaceRef = conversation.WorkspaceRef
		}
		model := input.Model
		if model == nil {
			model = conversation.LastModel
		}
		if model != nil && *model == "" {
			model = nil
		}
		run = Run{
			ID: runID, ConversationID: input.ConversationID, UserID: input.UserID, UserMessageID: messageID,
			GatewayID: conversation.GatewayID, Provider: provider, Model: model,
			ProviderSessionIDBefore: conversation.CurrentProviderSessionID, WorkspaceRef: workspaceRef,
			AgentSnapshot: jsonOrDefault(input.AgentSnapshot, `{}`), SkillRefs: jsonOrDefault(input.SkillRefs, `[]`),
			LocalSkillRefs: jsonOrDefault(input.LocalSkillRefs, `[]`), FileRefs: jsonOrDefault(input.FileRefs, `[]`),
			PromptSnapshot: prompt, Status: RunQueued, StateVersion: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.Exec(`INSERT INTO "local_conversation_runs"
            (id, conversation_id, user_id, user_message_id, gateway_id, provider, model,
             provider_session_id_before, workspace_ref, agent_snapshot, skill_refs, local_skill_refs,
             file_refs, prompt_snapshot, status, dispatch_version, state_version, persisted_through_seq,
             usage, created_at, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?::jsonb, ?::jsonb, ?, 'queued', 1, 1, 0, '{}'::jsonb, ?, ?)`,
			run.ID, run.ConversationID, run.UserID, run.UserMessageID, run.GatewayID, run.Provider, run.Model,
			run.ProviderSessionIDBefore, run.WorkspaceRef, string(run.AgentSnapshot), string(run.SkillRefs), string(run.LocalSkillRefs), string(run.FileRefs), run.PromptSnapshot, now, now).Error; err != nil {
			return err
		}
		if input.Workflow != nil {
			var sequence int64
			if err := tx.Raw(`SELECT COALESCE(MAX(r.workflow_request_sequence),0)+1 FROM local_conversation_runs r JOIN local_conversations c ON c.id=r.conversation_id WHERE c.workflow_step_id=?`, input.Workflow.StepID).Scan(&sequence).Error; err != nil {
				return err
			}
			revision, status := input.Workflow.InputRevision, "PENDING"
			run.WorkflowInputRevision = &revision
			run.WorkflowRequestSequence = &sequence
			run.WorkflowProjectionStatus = &status
			if err := tx.Model(&Run{}).Where("id=?", run.ID).Updates(map[string]any{"workflow_input_revision": revision, "workflow_request_sequence": sequence, "workflow_projection_status": status}).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`UPDATE "local_conversation_messages" SET run_id = ?, updated_at = ? WHERE id = ?`, runID, now, messageID).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE "local_conversations" SET updated_at = ? WHERE id = ? AND user_id = ?`, now, input.ConversationID, input.UserID).Error
	})
	return message, run, err
}

func (r *sqlRepository) TransitionRun(ctx context.Context, runID string, from, to RunStatus, stateVersion int64, metadata TransitionMetadata) error {
	if r == nil || r.db == nil {
		return ErrRepositoryNotConfigured
	}
	if err := ValidateTransition(from, to); err != nil {
		return err
	}
	now := time.Now().UTC()
	updates := map[string]any{"status": to, "state_version": gorm.Expr("state_version + 1"), "updated_at": now}
	if metadata.ReasonCode != "" {
		updates["status_reason_code"] = metadata.ReasonCode
	}
	if metadata.ReasonMessage != "" {
		updates["status_reason_message"] = metadata.ReasonMessage
	}
	if metadata.GatewayID != "" {
		updates["gateway_id"] = metadata.GatewayID
	}
	if metadata.DispatchRequestID != "" {
		updates["dispatch_request_id"] = metadata.DispatchRequestID
	}
	if metadata.AcceptedBootID != "" {
		updates["accepted_boot_id"] = metadata.AcceptedBootID
	}
	switch to {
	case RunDispatched:
		updates["dispatched_at"] = now
	case RunRunning:
		updates["started_at"] = now
		updates["unconfirmed_at"] = nil
	case RunRunningUnconfirmed:
		updates["unconfirmed_at"] = now
	case RunStopping:
		updates["stopping_at"] = now
	default:
		if to.Terminal() {
			updates["finished_at"] = now
		}
	}
	result := r.db.WithContext(ctx).Model(&Run{}).
		Where("id = ? AND status = ? AND state_version = ?", runID, from, stateVersion).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrStateVersionConflict
	}
	return nil
}

func (r *sqlRepository) PersistEventBatch(ctx context.Context, gatewayID, runID string, events []protocol.RunEvent) (EventBatchACK, error) {
	if r == nil || r.db == nil {
		return EventBatchACK{}, ErrRepositoryNotConfigured
	}
	if err := protocol.ValidateRunEvents(events); err != nil {
		return EventBatchACK{}, err
	}
	var ack EventBatchACK
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var run Run
		if err := tx.Raw(`SELECT id, conversation_id, gateway_id, status, started_at, accepted_boot_id, state_version, persisted_through_seq
            FROM "local_conversation_runs" WHERE id = ? AND gateway_id = ? FOR UPDATE`, runID, gatewayID).Scan(&run).Error; err != nil {
			return err
		}
		if run.ID == "" {
			return ErrConversationNotFound
		}
		for _, event := range events {
			if run.AcceptedBootID != nil && *run.AcceptedBootID != event.ExecutionBootID {
				return ErrExecutionBootMismatch
			}
		}
		if events[0].Seq > run.PersistedThroughSeq+1 {
			return ErrEventSequenceGap
		}
		// Validate projection before any document write.
		projection, err := ProjectEventBatch(run, events)
		if err != nil {
			return err
		}
		if projection.FinalTextRef != nil {
			projection.FinalText, err = r.resolveFinalText(ctx, tx, run, events, *projection.FinalTextRef, projection.FinalEventSeq)
			if err != nil {
				return err
			}
		}
		if r.events != nil {
			if err := r.events.Append(ctx, run, events); err != nil {
				return err
			}
		} else {
			for _, event := range events {
				payload, err := json.Marshal(event)
				if err != nil {
					return err
				}
				hash := EventPayloadSHA256(event)
				result := tx.Exec(`INSERT INTO "local_conversation_run_events"
                (run_id, seq, conversation_id, event_type, event_name, execution_boot_id,
                 data, payload_sha256, emitted_at, expires_at)
                VALUES (?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?)
                ON CONFLICT (run_id, seq) DO NOTHING`,
					runID, event.Seq, run.ConversationID, event.EventType, event.Name, event.ExecutionBootID,
					string(event.Data), hash, event.EmittedAt.Time.UTC(), time.Now().UTC().Add(90*24*time.Hour))
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					var existing struct {
						PayloadSHA256 []byte `gorm:"column:payload_sha256"`
					}
					if err := tx.Raw(`SELECT payload_sha256 FROM "local_conversation_run_events" WHERE run_id = ? AND seq = ?`, runID, event.Seq).Scan(&existing).Error; err != nil {
						return err
					}
					if !bytes.Equal(existing.PayloadSHA256, hash) {
						return fmt.Errorf("run %s seq %d: %w", runID, event.Seq, ErrEventPayloadConflict)
					}
				}
				_ = payload // marshaling above validates that the complete payload is serializable for hashing/debugging.
			}
		}

		if events[len(events)-1].Seq <= run.PersistedThroughSeq {
			ack = EventBatchACK{PersistedThroughSeq: run.PersistedThroughSeq, Status: run.Status}
			return nil
		}

		updates := map[string]any{"persisted_through_seq": projection.PersistedThroughSeq, "updated_at": time.Now().UTC()}
		if projection.Status != run.Status {
			updates["status"] = projection.Status
			updates["state_version"] = gorm.Expr("state_version + 1")
		}
		if projection.AcceptedBootID != "" {
			updates["accepted_boot_id"] = projection.AcceptedBootID
			updates["accepted_at"] = time.Now().UTC()
			updates["started_at"] = time.Now().UTC()
			updates["status_reason_code"] = nil
			updates["status_reason_message"] = nil
		}
		if projection.ProviderSessionID != "" {
			updates["provider_session_id_after"] = projection.ProviderSessionID
		}
		if projection.FinalText != "" {
			updates["final_text"] = projection.FinalText
		}
		if projection.ExitCode != nil {
			updates["exit_code"] = *projection.ExitCode
		}
		if projection.ErrorCode != "" {
			updates["status_reason_code"] = projection.ErrorCode
			updates["status_reason_message"] = projection.ErrorMessage
		}
		if len(projection.Usage) > 0 {
			updates["usage"] = string(projection.Usage)
		}
		if projection.Status.Terminal() {
			updates["finished_at"] = time.Now().UTC()
		}
		if err := tx.Model(&Run{}).Where("id = ?", runID).Updates(updates).Error; err != nil {
			return err
		}
		if projection.ProviderShouldLock || projection.ProviderSessionID != "" {
			conversationUpdates := map[string]any{"updated_at": time.Now().UTC()}
			if projection.ProviderShouldLock {
				conversationUpdates["provider_locked_at"] = time.Now().UTC()
			}
			if projection.ProviderSessionID != "" {
				conversationUpdates["current_provider_session_id"] = projection.ProviderSessionID
			}
			if err := tx.Model(&Conversation{}).Where("id = ?", run.ConversationID).Updates(conversationUpdates).Error; err != nil {
				return err
			}
		}
		if projection.Status.Terminal() && projection.FinalText != "" {
			if err := persistAssistantMessage(tx, run, projection.FinalText); err != nil {
				return err
			}
		}
		ack = EventBatchACK{PersistedThroughSeq: projection.PersistedThroughSeq, Status: projection.Status}
		return nil
	})
	if err != nil {
		return EventBatchACK{}, err
	}
	return ack, nil
}

func persistAssistantMessage(tx *gorm.DB, run Run, finalText string) error {
	messageID, err := newUUIDv7()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := tx.Exec(`INSERT INTO "local_conversation_messages"
        (id, conversation_id, run_id, role, content, content_meta, created_at, updated_at)
        VALUES (?, ?, ?, 'assistant', ?, '{}'::jsonb, ?, ?)
        ON CONFLICT DO NOTHING`, messageID, run.ConversationID, run.ID, finalText, now, now).Error; err != nil {
		return err
	}
	return tx.Exec(`UPDATE "local_conversation_runs" SET assistant_message_id = ? WHERE id = ? AND assistant_message_id IS NULL`, messageID, run.ID).Error
}

func (r *sqlRepository) DeleteExpiredEvents(ctx context.Context, before time.Time, limit int) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrRepositoryNotConfigured
	}
	if before.IsZero() {
		before = time.Now().UTC()
	}
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	result := r.db.WithContext(ctx).Exec(`WITH expired AS (
        SELECT e.run_id, e.seq
        FROM local_conversation_run_events e
        JOIN local_conversation_runs r ON r.id = e.run_id
        WHERE e.expires_at < ?
          AND r.status IN ('completed', 'failed', 'stopped', 'cancelled', 'interrupted')
          AND (r.final_text IS NOT NULL OR r.status IN ('stopped', 'cancelled', 'interrupted'))
        ORDER BY e.expires_at ASC
        LIMIT ?
    )
    DELETE FROM local_conversation_run_events e
    USING expired x
    WHERE e.run_id = x.run_id AND e.seq = x.seq`, before.UTC(), limit)
	return result.RowsAffected, result.Error
}

func newUUIDv7() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("generate UUIDv7: %w", err)
	}
	return id.String(), nil
}

func jsonOrDefault(value json.RawMessage, fallback string) json.RawMessage {
	if len(value) == 0 {
		return json.RawMessage(fallback)
	}
	return value
}
