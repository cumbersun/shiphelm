package workflowexecution

import (
	"errors"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gorm.io/gorm"
	"time"
)

type ConversationPolicy struct {
	AllowMultiple bool `json:"allowMultiple"`
}

func CheckConversationOperation(op string, multiple, existing bool) error {
	switch op {
	case "ensure", "restart":
		return nil
	case "create":
		if multiple {
			return nil
		}
		return fail(409, "MULTIPLE_CONVERSATIONS_DISABLED", "当前节点未开启多会话，请使用从头开始")
	case "restore":
		if multiple || !existing {
			return nil
		}
		return fail(409, "ACTIVE_CONVERSATION_EXISTS", "请先归档当前会话")
	default:
		return fail(400, "INVALID_CONVERSATION_OPERATION", "会话操作无效")
	}
}

type ConversationOperation struct {
	UserID          string
	ClientRequestID string
	StepID          string
	RequestHash     string
	ConversationID  string
}

func (ConversationOperation) TableName() string { return "workflow_conversation_operations" }

// The caller authorizes/locks the task and starts the transaction first.
// Empty creation has its own receipt: it must never enqueue a message or reuse a native session.
func (r *Runtime) NewConversation(instanceID, stepID, operation, sourceID string, input lc.CreateConversationInput, inputRevision, stepVersion int64) (lc.Conversation, error) {
	var row lc.Conversation
	if !validID(input.ClientRequestID) || input.InitialContent != nil {
		return row, fail(400, "INVALID_REQUEST", "新建会话请求无效")
	}
	hash := Hash([]any{stepID, operation, sourceID, input.Title, input.WorkspaceRef, input.Provider, input.Model})
	var receipt ConversationOperation
	// Lock the user/request key as well as the step to deduplicate retries across different task URLs.
	if err := r.DB.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", r.ActorID+":"+input.ClientRequestID).Error; err != nil {
		return row, err
	}
	err := r.DB.Where("user_id=? AND client_request_id=?", r.ActorID, input.ClientRequestID).Take(&receipt).Error
	if err == nil {
		if receipt.RequestHash != hash {
			return row, fail(409, "REQUEST_CONFLICT", "请求编号已用于其他操作")
		}
		return row, r.DB.Where("id=? AND user_id=?", receipt.ConversationID, r.ActorID).Take(&row).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return row, err
	}
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return row, err
	}
	if s.InputRevision != inputRevision || s.StateVersion != stepVersion {
		return row, fail(409, "VERSION_CONFLICT", "节点已更新，请刷新后重试")
	}
	if s.Status != "READY" || (i.Status != "ACTIVE" && i.Status != "NOT_STARTED") {
		return row, fail(409, "STEP_NOT_READY", "请先重新处理此节点")
	}
	if r.CheckWritable != nil {
		if err = r.CheckWritable(); err != nil {
			return row, err
		}
	}
	if n.Type != "agent" && n.Type != "human-check" {
		return row, fail(400, "INVALID_STEP", "当前节点不支持对话")
	}
	var count int64
	if err = r.DB.Model(&lc.Conversation{}).Where("workflow_step_id=? AND user_id=? AND status='active'", stepID, r.ActorID).Count(&count).Error; err != nil {
		return row, err
	}
	multiple := n.ConversationPolicy != nil && n.ConversationPolicy.AllowMultiple
	if err = CheckConversationOperation(operation, multiple, count > 0); err != nil {
		return row, err
	}
	if operation == "ensure" && count > 0 {
		return row, fail(409, "ACTIVE_CONVERSATION_EXISTS", "当前节点已有会话，请选择后继续")
	}
	if operation == "restart" {
		var source lc.Conversation
		if err = r.DB.Where("id=? AND user_id=? AND workflow_step_id=? AND status='active'", sourceID, r.ActorID, stepID).Take(&source).Error; err != nil {
			return row, fail(409, "SOURCE_CONVERSATION_CHANGED", "原会话已变化，请刷新后重试")
		}
		input.Provider, input.Model, input.WorkspaceRef = source.Provider, source.LastModel, source.WorkspaceRef
		if !multiple {
			if err = r.DB.Model(&source).Updates(map[string]any{"status": "archived", "archived_at": time.Now().UTC(), "updated_at": time.Now().UTC()}).Error; err != nil {
				return row, err
			}
		}
	}
	input.UserID = r.ActorID
	input.WorkflowStepID = &stepID
	input.WorkItemID = &r.TaskID
	row, err = lc.NewRepository(r.DB).CreateConversation(r.DB.Statement.Context, input)
	if err != nil {
		return row, err
	}
	receipt = ConversationOperation{UserID: r.ActorID, ClientRequestID: input.ClientRequestID, StepID: stepID, RequestHash: hash, ConversationID: row.ID}
	return row, r.DB.Create(&receipt).Error
}
func (r *Runtime) ArchiveConversation(instanceID, stepID, conversationID string, archived bool) error {
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return err
	}
	var row lc.Conversation
	if err = r.DB.Where("id=? AND user_id=? AND workflow_step_id=?", conversationID, r.ActorID, stepID).Take(&row).Error; err != nil {
		return err
	}
	if !archived {
		if s.Status != "READY" || (i.Status != "ACTIVE" && i.Status != "NOT_STARTED") {
			return fail(409, "STEP_NOT_READY", "请先重新处理此节点")
		}
		if r.CheckWritable != nil {
			if err = r.CheckWritable(); err != nil {
				return err
			}
		}
		var count int64
		if err = r.DB.Model(&lc.Conversation{}).Where("workflow_step_id=? AND user_id=? AND status='active' AND id<>?", stepID, r.ActorID, conversationID).Count(&count).Error; err != nil {
			return err
		}
		if err = CheckConversationOperation("restore", n.ConversationPolicy != nil && n.ConversationPolicy.AllowMultiple, count > 0); err != nil {
			return err
		}
	}
	updates := map[string]any{"status": "active", "archived_at": nil, "updated_at": time.Now().UTC()}
	if archived {
		updates["status"] = "archived"
		updates["archived_at"] = time.Now().UTC()
	}
	return r.DB.Model(&row).Updates(updates).Error
}
