package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

var agentMissionNoPattern = regexp.MustCompile(`^(?i:MIS-)?([0-9]+)$`)

func (l *AgentMCPLogic) resolveAgentMissionRef(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if id, err := uuid.Parse(value); err == nil && id != uuid.Nil {
		return id.String(), nil
	}
	match := agentMissionNoPattern.FindStringSubmatch(value)
	if match == nil {
		return "", fmt.Errorf("%w: mission must be a UUID or MIS-number", ErrAgentValidation)
	}
	number, err := strconv.ParseUint(match[1], 10, 63)
	if err != nil || number == 0 {
		return "", fmt.Errorf("%w: invalid MIS-number", ErrAgentValidation)
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", fmt.Errorf("missions model not configured")
	}
	var id string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("missions").Select("id").Where("mission_no = ? AND deleted_at IS NULL", strconv.FormatUint(number, 10)).Limit(1).Scan(&id).Error; err != nil {
		return "", err
	}
	if id == "" {
		return "", model.ErrMissionNotFound
	}
	return id, nil
}

func (l *AgentMCPLogic) GetMission(ref string, sections ...string) (map[string]any, error) {
	for _, section := range sections {
		if section != "documents" && section != "" {
			return nil, fmt.Errorf("%w: unsupported section", ErrAgentValidation)
		}
	}
	id, err := l.resolveAgentMissionRef(ref)
	if err != nil {
		return nil, err
	}
	data, err := NewMissionService(l.ctx, l.svcCtx).Get(id)
	if err != nil {
		return nil, err
	}
	if data.TaskType == "acceptance" {
		public := types.AgentMissionDetail{ID: data.ID, MissionNo: data.MissionNo, Title: data.Title, Description: data.Description, SpaceID: data.SpaceID, Status: data.Status, Priority: data.Priority, TaskType: data.TaskType, AssigneeUserID: data.AssigneeUserID, PlannedStartAt: data.PlannedStartAt, PlannedEndAt: data.PlannedEndAt, AcceptanceResult: data.AcceptanceResult, Acceptance: data.Acceptance}
		encoded, err := json.Marshal(public)
		if err != nil {
			return nil, err
		}
		var result map[string]any
		if err := json.Unmarshal(encoded, &result); err != nil {
			return nil, err
		}
		return result, nil
	}
	result := l.agentMissionResult(data)
	protectedErr := l.ensureAgentMissionDeletable(id)
	if protectedErr != nil && !errors.Is(protectedErr, ErrAgentBusinessRule) {
		return nil, protectedErr
	}
	caps := missionCapabilities(l.ctx, data, protectedErr != nil)
	result["version"] = data.UpdatedAt
	result["allowed_actions"] = caps.AllowedActions
	result["allowed_status_transitions"] = caps.AllowedStatusTransitions
	result["field_rules"] = caps.FieldRules
	result["blocked_reasons"] = caps.BlockedReasons
	for _, section := range sections {
		if section == "documents" {
			docs, err := NewMissionArtifactService(l.ctx, l.svcCtx).List(id, types.ListMissionArtifactsQuery{})
			if err != nil {
				return nil, err
			}
			result["documents"] = docs.Artifacts
		}
	}
	return result, nil
}

type agentMissionMutation struct {
	MissionID         string          `json:"mission_id"`
	ExpectedUpdatedAt string          `json:"expected_updated_at"`
	Patch             json.RawMessage `json:"patch"`
}

func (l *AgentMCPLogic) WriteMission(operation, ref string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if operation != "create" && operation != "update" && operation != "delete" {
		return nil, fmt.Errorf("%w: invalid operation", ErrAgentValidation)
	}
	tool := "codrive.mission." + operation
	if err := validateAgentWriteRequest(req, tool); err != nil {
		return nil, err
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	var fields agentMissionFields
	var mutation agentMissionMutation
	var id string
	if operation == "create" {
		if err := decodeAgentArguments(req.Arguments, &fields); err != nil {
			return nil, err
		}
		if fields.SpaceID == nil {
			space := ctxkey.GetCallerSpaceID(l.ctx)
			fields.SpaceID = &space
		}
		if !agentMissionUUID(*fields.SpaceID) {
			return nil, fmt.Errorf("%w: space_id or current page space is required", ErrAgentValidation)
		}
		if err := NewSearchQueryLogic(l.ctx, l.svcCtx).ensureQuerySpacesAuthorized([]string{*fields.SpaceID}); err != nil {
			return nil, ErrMissionPermissionDenied
		}
	} else {
		if err := decodeAgentArguments(req.Arguments, &mutation); err != nil {
			return nil, err
		}
		id, err = l.resolveAgentMissionRef(ref)
		if err != nil {
			return nil, err
		}
		argumentID, err := l.resolveAgentMissionRef(mutation.MissionID)
		if err != nil {
			return nil, err
		}
		if id != argumentID {
			return nil, fmt.Errorf("%w: path and mission_id differ", ErrAgentValidation)
		}
		if _, err := time.Parse(time.RFC3339Nano, mutation.ExpectedUpdatedAt); err != nil {
			return nil, fmt.Errorf("%w: expected_updated_at is required", ErrAgentValidation)
		}
		if operation == "update" {
			if err := decodeAgentArguments(mutation.Patch, &fields); err != nil {
				return nil, err
			}
			var entries map[string]json.RawMessage
			_ = json.Unmarshal(mutation.Patch, &entries)
			for key, value := range entries {
				if string(value) == "null" && key != "estimate_days" && key != "planned_start_at" && key != "planned_end_at" {
					return nil, fmt.Errorf("%w: %s cannot be null", ErrAgentValidation, key)
				}
			}
			if len(entries) == 0 {
				return nil, fmt.Errorf("%w: patch must not be empty", ErrAgentValidation)
			}
		} else if len(mutation.Patch) > 0 {
			return nil, fmt.Errorf("%w: delete does not accept patch", ErrAgentValidation)
		}
		// A replay must not reveal an object after the caller loses access.
		if err := NewMissionService(l.ctx, l.svcCtx).ensureMissionReadable(id); err != nil {
			return nil, err
		}
	}
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: tool, Intent: "mission." + operation, ResourceType: "MISSION", ResourceID: id, ActionType: "AGENT_MISSION_" + strings.ToUpper(operation), SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, TurnID: req.MCPContext.TurnID, IdempotencyKey: req.MCPContext.IdempotencyKey}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		service := NewMissionService(tx.ctx, tx.svcCtx)
		service.sendMissionNotification = func(_ *MissionService, push larknotify.MissionNotificationPush) {
			run := func(_ *LifecycleAPILogic) { larknotify.SendMissionNotificationAsync(l.ctx, l.svcCtx.ConfPtr(), push) }
			if tx.lifecycle.afterCommit != nil {
				*tx.lifecycle.afterCommit = append(*tx.lifecycle.afterCommit, run)
			}
		}
		var result map[string]any
		var beforeResult map[string]any
		if operation == "create" {
			patch, _, err := prepareAgentMissionPatch(fields, nil, actor, tx.missionBodyOptions())
			if err != nil {
				return nil, err
			}
			create := types.CreateMissionRequest{SpaceID: *fields.SpaceID, Title: *patch.Title, Priority: "P2", EstimateDays: patch.EstimateDays, Members: *patch.Members, Businesses: *patch.Businesses}
			if patch.Description != nil {
				create.Description = *patch.Description
			}
			if patch.Priority != nil {
				create.Priority = *patch.Priority
			}
			if patch.IterationID != nil {
				create.IterationID = *patch.IterationID
			}
			if patch.PlannedStartAt.Set && !patch.PlannedStartAt.Null {
				create.PlannedStartAt = patch.PlannedStartAt.Value
			}
			if patch.PlannedEndAt.Set && !patch.PlannedEndAt.Null {
				create.PlannedEndAt = patch.PlannedEndAt.Value
			}
			if err := tx.validateAgentMissionIteration(create.IterationID, *fields.LeadBusinessID); err != nil {
				return nil, err
			}
			data, err := service.Create(&create)
			if err != nil {
				return nil, err
			}
			result = tx.agentMissionResult(data)
		} else {
			if err := service.ensureMissionReadable(id); err != nil {
				return nil, err
			}
			var row model.Mission
			if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", id).First(&row).Error; err != nil {
				return nil, missionError(err)
			}
			current, err := service.Get(id)
			if err != nil {
				return nil, err
			}
			beforeResult = tx.agentMissionResult(current)
			if !callerMayDeleteMission(tx.ctx, &row) && current.AssigneeUserID != actor {
				return nil, ErrMissionPermissionDenied
			}
			expected, _ := time.Parse(time.RFC3339Nano, mutation.ExpectedUpdatedAt)
			if !row.UpdatedAt.Equal(expected) {
				return nil, ErrObjectVersionConflict
			}
			if operation == "delete" {
				if row.Status == "completed" {
					return nil, fmt.Errorf("%w: completed mission cannot be deleted", ErrAgentBusinessRule)
				}
				if err := tx.ensureAgentMissionDeletable(id); err != nil {
					return nil, err
				}
				if err := service.Delete(id); err != nil {
					return nil, err
				}
				result = map[string]any{"id": id, "missionNo": formatMissionNo(row.MissionNo), "deleted": true}
			} else {
				patch, clearEstimate, err := prepareAgentMissionPatch(fields, current, actor, tx.missionBodyOptions())
				if err != nil {
					return nil, err
				}
				lead := missionLeadBusinessData(current.Businesses)
				if fields.LeadBusinessID != nil {
					lead = *fields.LeadBusinessID
				}
				if patch.IterationID != nil {
					if err := tx.validateAgentMissionIteration(*patch.IterationID, lead); err != nil {
						return nil, err
					}
				}
				data, err := service.Patch(id, &patch)
				if err != nil {
					return nil, err
				}
				if clearEstimate {
					if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Model(&model.Mission{}).Where("id = ?", id).UpdateColumn("estimate_days", nil).Error; err != nil {
						return nil, err
					}
					data.EstimateDays = nil
				}
				result = tx.agentMissionResult(data)
			}
		}
		result["side_effects"] = map[string]any{"notification_delivery": "unknown", "basis": "Business committed independently of asynchronous notification delivery"}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: agentMissionChanges(operation, beforeResult, result)}, nil
	})
}
func missionLeadBusinessData(rows []types.MissionBusinessData) string {
	for _, row := range rows {
		if row.BusinessType == "LEAD" {
			return row.BusinessID
		}
	}
	return ""
}
func (l *AgentMCPLogic) validateAgentMissionIteration(id, lead string) error {
	if id == "" {
		return nil
	}
	if l.svcCtx.BusinessRepo == nil || l.svcCtx.IterationModel == nil {
		return fmt.Errorf("mission iteration dependencies not configured")
	}
	business, err := l.svcCtx.BusinessRepo.Get(l.ctx, lead)
	if err != nil {
		return err
	}
	if err := NewMissionService(l.ctx, l.svcCtx).validateIteration(id); err != nil {
		return err
	}
	iteration, err := l.svcCtx.IterationModel.FindByID(l.ctx, id)
	if err != nil {
		return err
	}
	if (business.IterationMode != "week" && business.IterationMode != "biweek") || business.IterationMode != iteration.IterationType {
		return fmt.Errorf("%w: iteration does not match lead business iteration mode", ErrAgentValidation)
	}
	return nil
}
func (l *AgentMCPLogic) ensureAgentMissionDeletable(id string) error {
	var count int64
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT COUNT(*) FROM task_artifacts ta WHERE ta.deleted_at IS NULL AND ta.status = 'ACTIVE' AND ta.artifact_type = 'FINAL' AND
 (EXISTS(SELECT 1 FROM artifacts_owner_bindings ab WHERE ab.artifact_id::text=ta.id::text AND ab.owner_type='mission' AND ab.deleted_at IS NULL AND ab.owner_id::text=?) OR
 EXISTS(SELECT 1 FROM task_owner_bindings tb WHERE tb.task_id::text=ta.task_id::text AND tb.owner_type='mission' AND tb.deleted_at IS NULL AND tb.owner_id::text=?))`, id, id).Scan(&count).Error
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("%w: mission has protected final artifacts", ErrAgentBusinessRule)
	}
	return nil
}
func (l *AgentMCPLogic) agentMissionResult(data *types.MissionData) map[string]any {
	encoded, _ := json.Marshal(data)
	var result map[string]any
	_ = json.Unmarshal(encoded, &result)
	base := strings.TrimRight(l.svcCtx.ConfPtr().LarkNotify.BoardBaseURL, "/")
	result["url"] = base + "/project-space/tasks?spaceId=" + url.QueryEscape(data.SpaceID) + "&independentTask=" + url.QueryEscape(data.ID)
	return result
}

func agentMissionChanges(operation string, before, after map[string]any) []types.AgentChangeRecord {
	brief := func(value map[string]any) map[string]any {
		if value == nil {
			return nil
		}
		return map[string]any{"id": value["id"], "missionNo": value["missionNo"], "title": value["title"]}
	}
	if operation == "create" {
		return []types.AgentChangeRecord{{Field: "mission.created", After: brief(after)}}
	}
	if operation == "delete" {
		return []types.AgentChangeRecord{{Field: "mission.deleted", Before: brief(before)}}
	}
	changes := []types.AgentChangeRecord{}
	for _, key := range []string{"title", "description", "priority", "status", "iterationId", "assigneeUserId", "estimateDays", "plannedStartAt", "plannedEndAt", "businesses", "members"} {
		if !reflect.DeepEqual(before[key], after[key]) {
			changes = append(changes, types.AgentChangeRecord{Field: key, Before: before[key], After: after[key]})
		}
	}
	return changes
}
