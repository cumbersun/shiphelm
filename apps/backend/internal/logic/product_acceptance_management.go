package logic

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func (s *MissionService) AcceptanceCapabilities() (*types.AcceptanceCapabilities, error) {
	user, err := GetUserIDFromCtx(s.ctx)
	if err != nil || user == "" {
		return nil, productacceptance.ErrForbidden
	}
	canTest := s.RequireAcceptanceTestBench() == nil
	return &types.AcceptanceCapabilities{
		CanManage:      s.canManageAcceptance(),
		CanTest:        canTest,
		CanRecoverRuns: canTest && IsAdminFromCtx(s.ctx),
	}, nil
}
func (s *MissionService) RequireAcceptanceManager() error {
	capability, err := s.AcceptanceCapabilities()
	if err != nil {
		return err
	}
	if !capability.CanManage {
		return productacceptance.ErrForbidden
	}
	return nil
}
func (s *MissionService) acceptanceManager() (productacceptance.ManagementActor, error) {
	if err := s.RequireAcceptanceManager(); err != nil {
		return productacceptance.ManagementActor{}, err
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return productacceptance.ManagementActor{}, fmt.Errorf("acceptance database not configured")
	}
	user, _ := GetUserIDFromCtx(s.ctx)
	return productacceptance.ManagementActor{UserID: user, CanManage: true, RequirementScoped: !IsAdminFromCtx(s.ctx)}, nil
}
func (s *MissionService) AcceptanceDiagnostics(query productacceptance.DiagnosticsQuery) (productacceptance.DiagnosticsPage, error) {
	actor, err := s.acceptanceManager()
	if err != nil {
		return productacceptance.DiagnosticsPage{}, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).Diagnostics(s.ctx, actor, query)
}
func (s *MissionService) CreateManualAcceptanceReview(input types.CreateManualAcceptanceReviewRequest) (productacceptance.ManagementOutcome, error) {
	actor, err := s.acceptanceManager()
	if err != nil {
		return productacceptance.ManagementOutcome{}, err
	}
	id, err := uuid.Parse(input.RequirementID)
	if err != nil || id == uuid.Nil {
		return productacceptance.ManagementOutcome{}, productacceptance.ErrInvalidInput
	}
	conf := s.svcCtx.ConfPtr()
	module, err := conf.ProductAcceptanceReview.Snapshot()
	if err != nil {
		return productacceptance.ManagementOutcome{}, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).WithTaskCreated(s.notifyAcceptanceMissionCreated).CreateManualReview(s.ctx, actor, productacceptance.ManualReviewInput{RequirementID: id.String(), Role: productacceptance.Role(input.Role), ReviewerID: input.ReviewerID, Reason: input.Reason, IdempotencyKey: input.IdempotencyKey}, acceptanceSourceOptions(conf, module), larknotify.RequirementBoardURL(conf, id.String()), s.acceptanceEventWriter)
}
func (s *MissionService) OverrideAcceptanceAssignee(selection string, input types.OverrideAcceptanceAssigneeRequest) (productacceptance.ManagementOutcome, error) {
	actor, err := s.acceptanceManager()
	if err != nil {
		return productacceptance.ManagementOutcome{}, err
	}
	if input.ExpectedVersion == nil {
		return productacceptance.ManagementOutcome{}, productacceptance.ErrInvalidInput
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).OverrideSelectionAssignment(s.ctx, actor, productacceptance.OverrideAssignmentInput{SelectionID: selection, ReviewerID: input.ReviewerID, Reason: input.Reason, IdempotencyKey: input.IdempotencyKey, ExpectedVersion: *input.ExpectedVersion})
}

func (s *MissionService) AcceptanceReviewers(query productacceptance.ReviewerSearch) (productacceptance.ReviewerPage, error) {
	actor, err := s.acceptanceManager()
	if err != nil {
		return productacceptance.ReviewerPage{}, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).SearchReviewers(s.ctx, actor, query)
}

func (s *MissionService) MissedAcceptanceSchedules(query productacceptance.MissedSchedulesQuery) (productacceptance.MissedSchedulesPage, error) {
	if !IsAdminFromCtx(s.ctx) {
		return productacceptance.MissedSchedulesPage{}, productacceptance.ErrForbidden
	}
	actor, err := s.acceptanceManager()
	if err != nil {
		return productacceptance.MissedSchedulesPage{}, err
	}
	// Scope is trusted process configuration, never caller query parameters.
	query.Environment = config.NormalizeUploadEnvSegment(s.svcCtx.Config.Mode)
	query.PolicyKey = acceptancePolicyKey
	return productacceptance.NewStore(s.svcCtx.DefaultDB).MissedSchedules(s.ctx, actor, query)
}
func (s *MissionService) ResolveMissedAcceptanceSchedule(id string, input types.ResolveMissedAcceptanceScheduleRequest) (productacceptance.MissedSchedule, error) {
	if !IsAdminFromCtx(s.ctx) {
		return productacceptance.MissedSchedule{}, productacceptance.ErrForbidden
	}
	actor, err := s.acceptanceManager()
	if err != nil {
		return productacceptance.MissedSchedule{}, err
	}
	if input.ExpectedVersion == nil {
		return productacceptance.MissedSchedule{}, productacceptance.ErrInvalidInput
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).ResolveMissedSchedule(s.ctx, actor, productacceptance.ResolveMissedScheduleInput{ID: id, Environment: config.NormalizeUploadEnvSegment(s.svcCtx.Config.Mode), PolicyKey: acceptancePolicyKey, Reason: input.Reason, IdempotencyKey: input.IdempotencyKey, ExpectedVersion: *input.ExpectedVersion})
}
