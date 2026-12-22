package logic

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type CreateRequirementLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewCreateRequirementLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateRequirementLogic {
	return &CreateRequirementLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateRequirementLogic) CreateRequirement(req *types.CreateRequirementRequest) (*types.RequirementResponse, error) {
	var out *types.RequirementResponse
	err := NewLifecycleAPILogic(l.ctx, l.svcCtx).withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = NewCreateRequirementLogic(l.ctx, tx.svcCtx).createRequirementInTx(req)
		return err
	})
	return out, err
}

func (l *CreateRequirementLogic) createRequirementInTx(req *types.CreateRequirementRequest) (*types.RequirementResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	if strings.TrimSpace(req.ProjectID) == "" {
		return nil, fmt.Errorf("project_id is required")
	}
	if strings.TrimSpace(req.Title) == "" {
		return nil, fmt.Errorf("title is required")
	}
	if strings.TrimSpace(req.Description) == "" {
		return nil, fmt.Errorf("description is required")
	}

	req.Priority = strings.TrimSpace(req.Priority)
	if req.Priority == "" {
		req.Priority = model.DefaultRequirementPriority
	}
	validPriorities := map[string]bool{"P0": true, "P1": true, "P2": true, "P3": true}
	if !validPriorities[req.Priority] {
		return nil, fmt.Errorf("priority must be one of P0, P1, P2, P3")
	}

	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).validateRequirementProjectAssignment("", req.ProjectID); err != nil {
		return nil, err
	}

	now := time.Now()

	data := &model.Requirements{
		Id:               uuid.New().String(),
		ProjectId:        sql.NullString{String: req.ProjectID, Valid: true},
		Title:            req.Title,
		Description:      req.Description,
		Priority:         req.Priority,
		Status:           "PENDING",
		CurrentPhaseCode: "START",
		Extra:            "{}",
		ProposedAt:       sql.NullTime{Time: now, Valid: true},
	}

	if req.PmUserID != "" {
		data.PmUserId = sql.NullString{String: req.PmUserID, Valid: true}
	}
	if req.ProposerUserID != "" {
		data.ProposerUserId = sql.NullString{String: req.ProposerUserID, Valid: true}
	}
	if req.ExpectedReleaseAt != "" {
		t, err := time.Parse(time.RFC3339, req.ExpectedReleaseAt)
		if err != nil {
			return nil, fmt.Errorf("expected_release_at must be RFC3339 format")
		}
		data.ExpectedReleaseAt = sql.NullTime{Time: t, Valid: true}
	}

	if _, err := l.svcCtx.RequirementsModel.Insert(l.ctx, data); err != nil {
		return nil, err
	}

	return requirementToResponse(data), nil
}

func requirementToResponse(r *model.Requirements) *types.RequirementResponse {
	resp := &types.RequirementResponse{
		ID:               r.Id,
		RequirementNo:    r.RequirementNo,
		Title:            r.Title,
		Description:      r.Description,
		Priority:         r.Priority,
		Status:           r.Status,
		CurrentPhaseCode: r.CurrentPhaseCode,
		Members:          []types.LifecycleProjectRoleGroup{},
		Summary:          r.Summary.String,
		CreatedAt:        r.CreatedAt.Format(time.RFC3339),
		UpdatedAt:        r.UpdatedAt.Format(time.RFC3339),
	}
	if r.PmUserId.Valid {
		resp.PmUserID = r.PmUserId.String
	}
	if r.ProjectId.Valid {
		resp.ProjectID = r.ProjectId.String
	}
	if r.ProposerUserId.Valid {
		resp.ProposerUserID = r.ProposerUserId.String
	}
	if r.ExpectedReleaseAt.Valid {
		resp.ExpectedReleaseAt = r.ExpectedReleaseAt.Time.Format(time.RFC3339)
	}
	if r.StartedAt.Valid {
		resp.StartedAt = r.StartedAt.Time.Format(time.RFC3339)
	}
	if r.CompletedAt.Valid {
		resp.CompletedAt = r.CompletedAt.Time.Format(time.RFC3339)
	}
	if r.TerminatedAt.Valid {
		resp.TerminatedAt = r.TerminatedAt.Time.Format(time.RFC3339)
	}
	return resp
}
