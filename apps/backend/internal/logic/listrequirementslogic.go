package logic

import (
	"context"
	"fmt"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	defaultPage     = 1
	defaultPageSize = 20
	maxPageSize     = 100
)

type ListRequirementsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListRequirementsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListRequirementsLogic {
	return &ListRequirementsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListRequirementsLogic) ListRequirements(req *types.ListRequirementsRequest) (*types.ListRequirementsResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	page := req.Page
	if page <= 0 {
		page = defaultPage
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	filter := model.RequirementsFilter{
		ProjectID: req.ProjectID,
		Status:    req.Status,
		Priority:  req.Priority,
	}

	total, err := l.svcCtx.RequirementsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}

	offset := (page - 1) * pageSize
	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, filter, offset, pageSize)
	if err != nil {
		return nil, err
	}
	apiLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	batch, err := apiLogic.loadRequirementBatchData(rows)
	if err != nil {
		return nil, err
	}

	items := make([]types.RequirementResponse, 0, len(rows))
	for _, r := range rows {
		item := requirementToResponse(r)
		item.Members = buildRequirementMembersFromBatch(r, batch)
		if len(item.Members) == 0 {
			item.Members = membersFromExtra(r.Extra)
		}
		items = append(items, *item)
	}

	return &types.ListRequirementsResponse{
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		List:     items,
	}, nil
}
