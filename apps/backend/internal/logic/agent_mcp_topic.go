package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/logic/topic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"strconv"
)

func (l *AgentMCPLogic) ListAgentTopics(kind, scope, parent, cursor string, limit int) (map[string]any, error) {
	user, e := GetUserIDFromCtx(l.ctx)
	if e != nil {
		return nil, e
	}
	r, e := topic.New(l.svcCtx).AgentPage(l.ctx, user, kind, scope, parent, cursor, limit)
	return r, agentTopicError(e)
}
func (l *AgentMCPLogic) GetAgentTopic(kind, id string, rangeArgs ...string) (map[string]any, error) {
	user, e := GetUserIDFromCtx(l.ctx)
	if e != nil {
		return nil, e
	}
	offset, limit, expected := 0, 4000, ""
	if len(rangeArgs) > 0 && rangeArgs[0] != "" {
		offset, e = strconv.Atoi(rangeArgs[0])
		if e != nil {
			return nil, ErrAgentValidation
		}
	}
	if len(rangeArgs) > 1 && rangeArgs[1] != "" {
		limit, e = strconv.Atoi(rangeArgs[1])
		if e != nil {
			return nil, ErrAgentValidation
		}
	}
	if len(rangeArgs) > 2 {
		expected = rangeArgs[2]
	}
	r, e := topic.New(l.svcCtx).AgentGetRange(l.ctx, user, kind, id, offset, limit, expected)
	return r, agentTopicError(e)
}
func agentTopicError(e error) error {
	switch {
	case errors.Is(e, topic.ErrForbidden), errors.Is(e, repo.ErrTopicForbidden):
		return ErrAgentArtifactNotFound
	case errors.Is(e, repo.ErrTopicNotFound):
		return ErrAgentArtifactNotFound
	case errors.Is(e, repo.ErrAgentTopicConflict):
		return ErrObjectVersionConflict
	case errors.Is(e, topic.ErrAgentValidation):
		return ErrAgentValidation
	case errors.Is(e, topic.ErrTopicDisabled):
		return fmt.Errorf("%w: topic module not ready", ErrAgentBusinessRule)
	}
	return e
}
func (l *AgentMCPLogic) SaveAgentTopic(kind, scope, id string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	tool := "codrive.topic.save"
	if kind == "message" {
		tool = "codrive.discussion.save"
	}
	if e := validateAgentWriteRequest(req, tool); e != nil {
		return nil, e
	}
	var a topic.AgentMutation
	if e := decodeAgentArguments(req.Arguments, &a); e != nil {
		return nil, e
	}
	if a.Kind != kind || a.ID != id {
		return nil, ErrAgentValidation
	}
	if kind == "topic" && id == "" {
		if a.RoomID != scope {
			return nil, ErrAgentValidation
		}
	} else if kind != "document" || id == "" {
		if a.TopicID != scope {
			return nil, ErrAgentValidation
		}
	}
	user, e := GetUserIDFromCtx(l.ctx)
	if e != nil {
		return nil, e
	}
	service := topic.New(l.svcCtx)
	if e = service.AgentValidate(l.ctx, user, a); e != nil {
		return nil, agentTopicError(e)
	}
	canonical, _ := json.Marshal(a)
	h := sha256.Sum256(canonical)
	fingerprint := hex.EncodeToString(h[:])
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: tool, Intent: kind + ".save", ResourceType: "TOPIC", ResourceID: id, ActionType: "AGENT_TOPIC_CREATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	if id != "" {
		meta.ActionType = "AGENT_TOPIC_UPDATE"
	}
	if kind == "document" {
		meta.ActionType = "AGENT_TOPIC_DOCUMENT_CREATE"
		if id != "" {
			meta.ActionType = "AGENT_TOPIC_DOCUMENT_UPDATE"
		}
	}
	if kind == "message" {
		meta.ActionType = "AGENT_DISCUSSION_SAVE"
	}
	return l.agentExternalOperation(meta, user, kind+":"+scope+":"+id, req.MCPContext.IdempotencyKey, fingerprint, 0, func(op string) (agentExternalOutcome, error) {
		r, e := service.AgentSave(l.ctx, user, a, op)
		if errors.Is(e, repo.ErrAgentTopicConflict) || errors.Is(e, topic.ErrForbidden) || errors.Is(e, topic.ErrAgentValidation) {
			return agentExternalOutcome{State: "failed", Result: map[string]any{"code": ClassifyAgentMCPError(agentTopicError(e)).Code}}, nil
		}
		return agentExternalOutcome{State: "succeeded", Result: r}, e
	}, func(op string) (agentExternalOutcome, error) {
		r, e := service.AgentReconcile(l.ctx, user, a, op)
		if e == nil {
			r["reconciled_from_current"] = true
		}
		return agentExternalOutcome{State: "succeeded", Result: r}, e
	})
}
