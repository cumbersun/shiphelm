package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/types"
)

func (s *MissionService) canManageAcceptance(requirementIDs ...string) bool {
	if IsAdminFromCtx(s.ctx) {
		return true
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return false
	}
	user, _ := GetUserIDFromCtx(s.ctx)
	if user == "" {
		return false
	}
	requirementID := ""
	if len(requirementIDs) > 0 {
		requirementID = requirementIDs[0]
		if requirementID == "" {
			return false
		}
	}
	allowed, err := productacceptance.NewStore(s.svcCtx.DefaultDB).IsRequirementPMO(s.ctx, user, requirementID)
	return err == nil && allowed
}

func (s *MissionService) canManageAcceptanceMission(id string) bool {
	if IsAdminFromCtx(s.ctx) {
		return true
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return false
	}
	var requirementID string
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Table("mission_acceptance_records").Where("mission_id=?", id).Pluck("requirement_id", &requirementID).Error; err != nil || requirementID == "" {
		return false
	}
	return s.canManageAcceptance(requirementID)
}
func (s *MissionService) Acceptance(id string) (*types.MissionAcceptanceData, error) {
	if err := s.ensureMissionReadable(id); err != nil {
		return nil, err
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("acceptance database not configured")
	}
	row, err := s.svcCtx.MissionsModel.FindOne(s.ctx, id)
	if err != nil {
		return nil, missionError(err)
	}
	if row.TaskType != "acceptance" {
		return nil, productacceptance.ErrInvalidState
	}
	var record productacceptance.Record
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Where("mission_id=?", id).Take(&record).Error; err != nil {
		return nil, err
	}
	return s.acceptanceData(row, record), nil
}

func (s *MissionService) acceptanceData(row *model.Mission, record productacceptance.Record) *types.MissionAcceptanceData {
	user, _ := GetUserIDFromCtx(s.ctx)
	canWrite := user != "" && user == record.ReviewerID && record.AssignmentState == "assigned" && row.Status != "canceled"
	var result *string
	if record.Result != nil {
		value := string(*record.Result)
		result = &value
	}
	manager := s.canManageAcceptance(record.RequirementID)
	canManageDocuments := user != "" && row.Status != "completed" && row.Status != "canceled"
	return &types.MissionAcceptanceData{RequirementID: record.RequirementID, Role: string(record.Role), ReviewerID: record.ReviewerID, AssignmentState: record.AssignmentState, Result: result, Explanation: record.Explanation, ResultVersion: record.ResultVersion, CanSubmitAcceptance: canWrite, CanComplete: canWrite && row.Status != "completed", CanManage: manager, CanEditMetadata: user != "" && (user == record.ReviewerID || manager), CanManageDocuments: canManageDocuments}
}
func (s *MissionService) SaveAcceptanceResult(id string, req types.SaveMissionAcceptanceResultRequest) (*productacceptance.ResultOutcome, error) {
	if err := s.ensureMissionReadable(id); err != nil {
		return nil, err
	}
	user, err := GetUserIDFromCtx(s.ctx)
	if err != nil || user == "" {
		return nil, ErrMissionPermissionDenied
	}
	result := productacceptance.Result(req.Result)
	if req.ExpectedVersion == nil || *req.ExpectedVersion < 0 || !result.Valid() || strings.TrimSpace(req.IdempotencyKey) == "" {
		return nil, fmt.Errorf("%w: result, expectedVersion and idempotencyKey are required", ErrMissionInvalidInput)
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("acceptance database not configured")
	}
	out, err := productacceptance.NewStore(s.svcCtx.DefaultDB).SaveResult(s.ctx, productacceptance.ResultInput{MissionID: id, ActorID: user, Result: result, Explanation: req.Explanation, ExpectedVersion: *req.ExpectedVersion, IdempotencyKey: req.IdempotencyKey}, s.acceptanceEventWriter)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

type AcceptanceHistoryItem struct {
	ID            string    `json:"id"`
	OldResult     *string   `json:"oldResult"`
	NewResult     string    `json:"newResult"`
	Explanation   string    `json:"explanation"`
	ResultVersion int64     `json:"resultVersion"`
	ActorID       string    `json:"actorId"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (s *MissionService) AcceptanceHistory(id string) ([]AcceptanceHistoryItem, error) {
	if _, err := s.Acceptance(id); err != nil {
		return nil, err
	}
	rows := []AcceptanceHistoryItem{}
	err := s.svcCtx.DefaultDB.WithContext(s.ctx).Table("product_acceptance_action_receipts").Select("id,old_result,new_result,result_version,actor_id,created_at,explanation").Where("receipt_scope='result_history' AND mission_id=?", id).Order("result_version DESC").Scan(&rows).Error
	return rows, err
}

func (s *MissionService) patchAcceptance(id string, req *types.PatchMissionRequest) (*types.MissionData, error) {
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("acceptance database not configured")
	}
	if req == nil {
		return nil, ErrMissionInvalidInput
	}
	if req.Title != nil || req.Description != nil || req.Businesses != nil || req.Members != nil || req.PlannedStartAt.Set || req.PlannedEndAt.Set {
		return nil, fmt.Errorf("%w: acceptance source, assignee and original schedule are protected; use assign_reviewer to reassign", ErrMissionInvalidInput)
	}
	if req.ExpectedResultVersion == nil || strings.TrimSpace(req.IdempotencyKey) == "" {
		return nil, fmt.Errorf("%w: acceptance mutations require result version and idempotencyKey", ErrMissionInvalidInput)
	}
	action := productacceptance.Action(req.AcceptanceAction)
	metadata := req.Priority != nil || req.EstimateDays != nil || req.ClearEstimate || req.IterationID != nil
	if metadata && (action != "" || req.Status != nil) {
		return nil, fmt.Errorf("%w: submit metadata and task actions separately", ErrMissionInvalidInput)
	}
	if metadata {
		action = productacceptance.Edit
	}
	if action == "" && req.Status != nil && *req.Status == "in_progress" {
		action = productacceptance.Start
	}
	if req.Status != nil && (action != productacceptance.Start || *req.Status != "in_progress") {
		return nil, fmt.Errorf("%w: acceptance status changes require a domain action", ErrMissionInvalidInput)
	}
	if req.IterationID != nil {
		if err := s.validateIteration(*req.IterationID); err != nil {
			return nil, err
		}
	}

	actor, _ := GetUserIDFromCtx(s.ctx)
	legacyVersion := int64(0)
	if req.ExpectedMissionVersion != nil {
		legacyVersion = *req.ExpectedMissionVersion
	}
	_, err := productacceptance.NewStore(s.svcCtx.DefaultDB).ApplyAction(s.ctx, productacceptance.ActionInput{MissionID: id, ActorID: actor, CanManage: s.canManageAcceptanceMission(id), Action: action, Reason: req.ActionReason, NewReviewerID: req.NewReviewerID, ExpectedMissionVersion: legacyVersion, ExpectedResultVersion: *req.ExpectedResultVersion, IdempotencyKey: req.IdempotencyKey, ConfirmMissingResult: req.ConfirmMissingResult, Priority: req.Priority, EstimateDays: req.EstimateDays, ClearEstimate: req.ClearEstimate, IterationID: req.IterationID}, s.acceptanceEventWriter)
	if err != nil {
		return nil, err
	}
	return s.Get(id)
}
