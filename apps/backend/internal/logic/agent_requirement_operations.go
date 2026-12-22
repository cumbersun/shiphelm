package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func (l *AgentMCPLogic) RequirementSwitchPreview(ref, target string) (*types.LifecycleRequirementTypeSwitchPreview, error) {
	if target != requirementTypeQuick && target != requirementTypeProduct {
		return nil, fmt.Errorf("%w: target_type must be QUICK_OPT or PRODUCT", ErrAgentValidation)
	}
	id, err := l.resolveAgentRequirementRef(ref)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.EnsureRequirementReadable(id); err != nil {
		return nil, err
	}
	return l.lifecycle.PreviewRequirementTypeSwitch(id, target)
}

func pageOperationMeta(ctx types.AgentMCPContext, id, resource, intent, action string) AgentAuditMeta {
	meta := AgentAuditMeta{ActionID: ctx.ActionID, Tool: "codrive." + intent, Intent: intent, ResourceID: id, ResourceType: resource, ActionType: action, SourceApp: ctx.SourceApp, MCPClientID: ctx.MCPClientID, TurnID: ctx.TurnID, ConfirmationMode: ctx.ConfirmationMode, AuthorizationNote: ctx.AuthorizationNote, IdempotencyKey: ctx.IdempotencyKey}
	if resource == "REQUIREMENT" {
		meta.RequirementID = id
	}
	return meta
}

func pageOperationResult(meta AgentAuditMeta, result map[string]any, changes []types.AgentChangeRecord) *types.AgentActionResponse {
	return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: changes}
}

func (l *AgentMCPLogic) DeleteAgentRequirement(id string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: body is required", ErrAgentValidation)
	}
	if err := validateAgentWriteRequest(req, "codrive.requirement.delete"); err != nil {
		return nil, err
	}
	var args struct {
		ID      string `json:"requirement_id"`
		Version string `json:"expected_version"`
	}
	if err := decodeAgentArguments(req.Arguments, &args); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil || id != args.ID || strings.TrimSpace(args.Version) == "" {
		return nil, fmt.Errorf("%w: confirmed ID and version are required", ErrAgentValidation)
	}
	meta := pageOperationMeta(req.MCPContext, id, "REQUIREMENT", "requirement.delete", "AGENT_REQUIREMENT_DELETE")
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if err := tx.lifecycle.EnsureRequirementReadable(id); err != nil {
			return nil, err
		}
		row, err := findRequirementForUpdate(tx.ctx, tx.svcCtx, id)
		if err != nil {
			return nil, err
		}
		if err = ensureAgentRequirementExpectedVersion(row.UpdatedAt, args.Version); err != nil {
			return nil, err
		}
		if _, err = tx.lifecycle.deleteRequirementInTx(id); err != nil {
			return nil, err
		}
		return pageOperationResult(meta, map[string]any{"id": id, "requirement_no": row.RequirementNo, "title": row.Title, "deleted": true}, []types.AgentChangeRecord{{Field: "deleted", Before: false, After: true}}), nil
	})
}

func (l *AgentMCPLogic) SwitchAgentRequirementType(id string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: body is required", ErrAgentValidation)
	}
	if err := validateAgentWriteRequest(req, "codrive.requirement.switch_type"); err != nil {
		return nil, err
	}
	var args struct {
		ID     string `json:"requirement_id"`
		Target string `json:"target_type"`
		Source string `json:"source_version"`
		Plan   string `json:"plan_version"`
	}
	if err := decodeAgentArguments(req.Arguments, &args); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil || args.ID != id || args.Source == "" || args.Plan == "" || (args.Target != requirementTypeQuick && args.Target != requirementTypeProduct) {
		return nil, fmt.Errorf("%w: confirmed ID, target and preview versions are required", ErrAgentValidation)
	}
	if err := l.lifecycle.EnsureRequirementReadable(id); err != nil {
		return nil, err
	}
	meta := pageOperationMeta(req.MCPContext, id, "REQUIREMENT", "requirement.switch_type", "AGENT_REQUIREMENT_SWITCH_TYPE")
	native := &types.LifecycleRequirementTypeSwitchRequest{TargetType: args.Target, SourceVersion: args.Source, PlanVersion: args.Plan, IdempotencyKey: "agent-" + meta.ActionID}
	var receipt *types.AgentActionResponse
	_, err := l.lifecycle.switchRequirementTypeWithCommit(id, native, func(apply func(*LifecycleAPILogic) error) error {
		var writeErr error
		receipt, writeErr = l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
			if err := apply(tx.lifecycle); err != nil {
				return nil, err
			}
			row, err := tx.lifecycle.buildRequirementFromID(id)
			if err != nil {
				return nil, err
			}
			return pageOperationResult(meta, map[string]any{"id": id, "requirement_no": row.RequirementNo, "title": row.Title, "target_type": args.Target, "template_id": row.TemplateID}, []types.AgentChangeRecord{{Field: "requirement_type", Before: oppositeRequirementSwitchType(args.Target), After: args.Target}}), nil
		})
		return writeErr
	})
	if err != nil {
		return nil, err
	}
	if receipt == nil {
		return nil, ErrObjectVersionConflict
	}
	return receipt, nil
}
