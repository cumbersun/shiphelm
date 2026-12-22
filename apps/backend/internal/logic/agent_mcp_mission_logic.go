package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
	"strings"
)

func decodeAgentMissionAct(raw json.RawMessage) (types.AgentMissionActArguments, error) {
	var a types.AgentMissionActArguments
	if err := decodeAgentArguments(raw, &a); err != nil {
		return a, err
	}
	id, err := uuid.Parse(strings.TrimSpace(a.MissionID))
	if err != nil || id == uuid.Nil {
		return a, fmt.Errorf("%w: Mission UUID required", ErrAgentValidation)
	}
	a.MissionID = id.String()
	if a.ExpectedResultVersion == nil || *a.ExpectedResultVersion < 0 || *a.ExpectedResultVersion > 1<<53-1 {
		return a, fmt.Errorf("%w: safe result version required; read mission.get", ErrAgentValidation)
	}
	management := false
	switch a.Action {
	case "save_result":
		if a.Result == nil || !productacceptance.Result(*a.Result).Valid() {
			return a, ErrAgentValidation
		}
	case "start", "complete":
	case "reopen", "cancel", "restore", "assign_reviewer":
		management = true
	default:
		return a, ErrAgentValidation
	}
	if a.Action == "save_result" && a.Result != nil && *a.Result == "not_required" && strings.TrimSpace(a.Explanation) == "" {
		return a, fmt.Errorf("%w: 不需要复验时说明必填", ErrAgentValidation)
	}
	if a.Action != "save_result" && (a.Result != nil || a.Explanation != "") {
		return a, ErrAgentValidation
	}
	if a.ConfirmMissingResult && a.Action != "complete" {
		return a, ErrAgentValidation
	}
	if management && strings.TrimSpace(a.Reason) == "" {
		return a, fmt.Errorf("%w: reason required", ErrAgentValidation)
	}
	if !management && a.Reason != "" {
		return a, ErrAgentValidation
	}
	if a.Action == "assign_reviewer" {
		id, err := uuid.Parse(a.NewReviewerID)
		if err != nil || id == uuid.Nil {
			return a, ErrAgentValidation
		}
		a.NewReviewerID = id.String()
	} else if a.NewReviewerID != "" {
		return a, ErrAgentValidation
	}
	return a, nil
}

func (l *AgentMCPLogic) ActOnMission(id string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, ErrAgentValidation
	}
	a, err := decodeAgentMissionAct(req.Arguments)
	if err != nil {
		return nil, err
	}
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil || parsed == uuid.Nil || parsed.String() != a.MissionID {
		return nil, ErrAgentValidation
	}
	actor, err := l.validateAgentWrite(req, "codrive.mission.act")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.MCPContext.IdempotencyKey) == "" || len(req.MCPContext.IdempotencyKey) > 190 {
		return nil, fmt.Errorf("%w: idempotency key required", ErrAgentValidation)
	}
	actionType := "AGENT_MISSION_ACTION"
	if a.Action == "save_result" {
		actionType = "AGENT_MISSION_RESULT"
	}
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: "codrive.mission.act", Intent: "mission." + a.Action, ResourceType: "MISSION", ResourceID: a.MissionID, ActionType: actionType, SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		service := NewMissionService(tx.ctx, tx.svcCtx)
		if err := service.ensureMissionReadable(a.MissionID); err != nil {
			return nil, err
		}
		// The outer action transaction retains this lock through audit persistence.
		var mission struct {
			ID, TaskType, Status string
		}
		if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("missions").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND deleted_at IS NULL", a.MissionID).Take(&mission).Error; err != nil {
			return nil, err
		}
		if mission.TaskType != "acceptance" {
			return nil, productacceptance.ErrInvalidState
		}
		var before productacceptance.Record
		if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Where("mission_id=?", a.MissionID).Take(&before).Error; err != nil {
			return nil, err
		}
		store := productacceptance.NewStore(tx.svcCtx.DefaultDB)
		result := types.AgentMissionActResult{MissionID: a.MissionID, Action: a.Action, Status: mission.Status}
		legacyVersion := int64(0)
		if a.ExpectedMissionVersion != nil {
			legacyVersion = *a.ExpectedMissionVersion
		}
		key := "agent:" + req.MCPContext.IdempotencyKey
		changes := []types.AgentChangeRecord{}
		if a.Action == "save_result" {
			out, err := store.SaveResult(tx.ctx, productacceptance.ResultInput{MissionID: a.MissionID, ActorID: actor, Result: productacceptance.Result(*a.Result), Explanation: a.Explanation, ExpectedVersion: *a.ExpectedResultVersion, ExpectedMissionVersion: a.ExpectedMissionVersion, IdempotencyKey: key}, service.acceptanceEventWriter)
			if err != nil {
				return nil, err
			}
			value := string(out.Result)
			result.Result = &value
			result.ResultVersion = out.ResultVersion
			if out.Status != "" {
				result.Status = out.Status
			}
			result.Changed = out.Changed || result.Status != mission.Status
			if result.Status != mission.Status {
				changes = append(changes, types.AgentChangeRecord{Field: "mission.status", Before: mission.Status, After: result.Status})
			}
			if out.Changed {
				changes = append(changes, types.AgentChangeRecord{Field: "acceptance.result", Before: before.Result, After: out.Result})
			}
		} else {
			out, err := store.ApplyAction(tx.ctx, productacceptance.ActionInput{MissionID: a.MissionID, ActorID: actor, CanManage: service.canManageAcceptanceMission(a.MissionID), Action: productacceptance.Action(a.Action), Reason: a.Reason, NewReviewerID: a.NewReviewerID, ExpectedMissionVersion: legacyVersion, ExpectedResultVersion: *a.ExpectedResultVersion, IdempotencyKey: key, ConfirmMissingResult: a.ConfirmMissingResult}, service.acceptanceEventWriter)
			if err != nil {
				return nil, err
			}
			result.Status = out.Status
			result.ResultVersion = out.ResultVersion
			result.Changed = out.Changed
			if out.Changed {
				changes = append(changes, types.AgentChangeRecord{Field: "mission.status", Before: mission.Status, After: out.Status})
				if a.Action == "assign_reviewer" {
					changes = []types.AgentChangeRecord{{Field: "mission.reviewer", Before: before.ReviewerID, After: out.ReviewerID}}
				}
			}
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID, Result: result, ResultRef: "/api/agent/actions/" + req.MCPContext.ActionID + "/result", ChangeRecords: changes}, nil
	})
}
