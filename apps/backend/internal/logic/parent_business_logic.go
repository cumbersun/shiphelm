package logic

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func (l *LifecycleAPILogic) ListParentBusinesses(q *types.ParentBusinessesQuery) (*types.ParentBusinessesResponse, error) {
	if l.svcCtx.ParentBusinessInfoModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if q == nil {
		q = &types.ParentBusinessesQuery{}
	}

	filter := model.ParentBusinessInfoFilter{
		BusinessId: strings.TrimSpace(q.BusinessID),
		SpaceId:    strings.TrimSpace(q.SpaceID),
	}

	total, err := l.svcCtx.ParentBusinessInfoModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}

	resp := &types.ParentBusinessesResponse{
		List:  []types.ParentBusiness{},
		Total: total,
	}
	if q.Paginate {
		resp.Page = q.Page
		resp.PageSize = q.PageSize
	}
	if total == 0 {
		return resp, nil
	}

	limit := int(total)
	offset := 0
	if q.Paginate {
		limit = q.PageSize
		offset = (q.Page - 1) * q.PageSize
	}

	rows, err := l.svcCtx.ParentBusinessInfoModel.FindList(l.ctx, filter, offset, limit)
	if err != nil {
		return nil, err
	}

	resp.List = make([]types.ParentBusiness, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		resp.List = append(resp.List, parentBusinessFromModel(row))
	}
	return resp, nil
}

func (l *LifecycleAPILogic) CreateParentBusiness(req *types.CreateParentBusinessRequest) (*types.ParentBusiness, error) {
	if l.svcCtx.ParentBusinessInfoModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}

	businessID := strings.TrimSpace(req.BusinessID)
	if businessID == "" {
		return nil, fmt.Errorf("businessId is required")
	}
	if len(businessID) > 50 {
		return nil, fmt.Errorf("businessId length must be <= 50")
	}

	businessName := strings.TrimSpace(req.BusinessName)
	if businessName == "" {
		return nil, fmt.Errorf("businessName is required")
	}
	if len(businessName) > 255 {
		return nil, fmt.Errorf("businessName length must be <= 255")
	}

	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		return nil, fmt.Errorf("spaceId is required")
	}
	if len(spaceID) > 255 {
		return nil, fmt.Errorf("spaceId length must be <= 255")
	}

	spaceName := strings.TrimSpace(req.SpaceName)
	if spaceName == "" {
		return nil, fmt.Errorf("spaceName is required")
	}
	if len(spaceName) > 255 {
		return nil, fmt.Errorf("spaceName length must be <= 255")
	}

	createdBy := strings.TrimSpace(req.CreatedBy)
	updatedBy := strings.TrimSpace(req.UpdatedBy)
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	if createdBy == "" {
		createdBy = actor
	}
	if updatedBy == "" {
		updatedBy = firstNonEmpty(createdBy, actor)
	}
	if len(createdBy) > 64 {
		return nil, fmt.Errorf("createdBy length must be <= 64")
	}
	if len(updatedBy) > 64 {
		return nil, fmt.Errorf("updatedBy length must be <= 64")
	}

	if _, err := l.svcCtx.ParentBusinessInfoModel.FindOneByBusinessId(l.ctx, businessID); err == nil {
		return nil, fmt.Errorf("business already exists")
	} else if err != model.ErrNotFound {
		return nil, err
	}

	row := &model.ParentBusinessInfo{
		BusinessId:   businessID,
		BusinessName: businessName,
		SpaceId:      spaceID,
		SpaceName:    spaceName,
		CreatedBy:    createdBy,
		UpdatedBy:    updatedBy,
	}
	if _, err := l.svcCtx.ParentBusinessInfoModel.Insert(l.ctx, row); err != nil {
		if strings.Contains(err.Error(), "uk_parent_business_id") {
			return nil, fmt.Errorf("business already exists")
		}
		return nil, err
	}

	created, err := l.svcCtx.ParentBusinessInfoModel.FindOne(l.ctx, row.Id)
	if err != nil {
		return nil, err
	}
	resp := parentBusinessFromModel(created)
	publishParentBusinessWebhookEventAsync(l.ctx, l.svcCtx, resp, "business.created")
	return &resp, nil
}

func (l *LifecycleAPILogic) PatchParentBusiness(id int64, req *types.PatchParentBusinessRequest) (*types.ParentBusiness, error) {
	if l.svcCtx.ParentBusinessInfoModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	if req.BusinessID == nil && req.BusinessName == nil && req.SpaceID == nil && req.SpaceName == nil && req.UpdatedBy == nil {
		return nil, fmt.Errorf("no fields to update")
	}

	row, err := l.svcCtx.ParentBusinessInfoModel.FindOne(l.ctx, id)
	if err == model.ErrNotFound {
		return nil, fmt.Errorf("parent business not found")
	}
	if err != nil {
		return nil, err
	}

	businessID := strings.TrimSpace(row.BusinessId)
	if req.BusinessID != nil {
		businessID = strings.TrimSpace(*req.BusinessID)
		if businessID == "" {
			return nil, fmt.Errorf("businessId is required")
		}
		if len(businessID) > 50 {
			return nil, fmt.Errorf("businessId length must be <= 50")
		}
		if existed, err := l.svcCtx.ParentBusinessInfoModel.FindOneByBusinessId(l.ctx, businessID); err == nil {
			if existed.Id != row.Id {
				return nil, fmt.Errorf("business already exists")
			}
		} else if err != model.ErrNotFound {
			return nil, err
		}
	}

	businessName := strings.TrimSpace(row.BusinessName)
	if req.BusinessName != nil {
		businessName = strings.TrimSpace(*req.BusinessName)
		if businessName == "" {
			return nil, fmt.Errorf("businessName is required")
		}
		if len(businessName) > 255 {
			return nil, fmt.Errorf("businessName length must be <= 255")
		}
	}

	spaceID := strings.TrimSpace(row.SpaceId)
	if req.SpaceID != nil {
		spaceID = strings.TrimSpace(*req.SpaceID)
		if spaceID == "" {
			return nil, fmt.Errorf("spaceId is required")
		}
		if len(spaceID) > 255 {
			return nil, fmt.Errorf("spaceId length must be <= 255")
		}
	}

	spaceName := strings.TrimSpace(row.SpaceName)
	if req.SpaceName != nil {
		spaceName = strings.TrimSpace(*req.SpaceName)
		if spaceName == "" {
			return nil, fmt.Errorf("spaceName is required")
		}
		if len(spaceName) > 255 {
			return nil, fmt.Errorf("spaceName length must be <= 255")
		}
	}

	updatedBy := strings.TrimSpace(row.UpdatedBy)
	if req.UpdatedBy != nil {
		updatedBy = strings.TrimSpace(*req.UpdatedBy)
	}
	if updatedBy == "" {
		updatedBy = strings.TrimSpace(l.resolveActorUserID(""))
	}
	if updatedBy == "" {
		updatedBy = currentUserID("")
	}
	if len(updatedBy) > 64 {
		return nil, fmt.Errorf("updatedBy length must be <= 64")
	}

	row.BusinessId = businessID
	row.BusinessName = businessName
	row.SpaceId = spaceID
	row.SpaceName = spaceName
	row.UpdatedBy = updatedBy
	if err := l.svcCtx.ParentBusinessInfoModel.Update(l.ctx, row); err != nil {
		if strings.Contains(err.Error(), "uk_parent_business_id") {
			return nil, fmt.Errorf("business already exists")
		}
		return nil, err
	}

	updated, err := l.svcCtx.ParentBusinessInfoModel.FindOne(l.ctx, id)
	if err != nil {
		return nil, err
	}
	resp := parentBusinessFromModel(updated)
	publishParentBusinessWebhookEventAsync(l.ctx, l.svcCtx, resp, "business.updated")
	return &resp, nil
}

func (l *LifecycleAPILogic) DeleteParentBusiness(id int64) (*types.DeleteResponse, error) {
	if l.svcCtx.ParentBusinessInfoModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	row, err := l.svcCtx.ParentBusinessInfoModel.FindOne(l.ctx, id)
	if err == model.ErrNotFound {
		return nil, fmt.Errorf("parent business not found")
	} else if err != nil {
		return nil, err
	}
	if err := l.svcCtx.ParentBusinessInfoModel.Delete(l.ctx, id); err != nil {
		return nil, err
	}
	publishParentBusinessWebhookEventAsync(l.ctx, l.svcCtx, parentBusinessFromModel(row), "business.deleted")
	return &types.DeleteResponse{ID: strconv.FormatInt(id, 10), Message: "deleted successfully"}, nil
}

func (l *LifecycleAPILogic) resolveRequirementParentBusinessSnapshot(parentBusinessID int64, providedName string) (sql.NullString, *int64, string, error) {
	if parentBusinessID <= 0 {
		name := strings.TrimSpace(providedName)
		if name == "" {
			return sql.NullString{}, nil, "", nil
		}
		return sql.NullString{}, nil, name, nil
	}
	if l.svcCtx.ParentBusinessInfoModel == nil {
		return sql.NullString{}, nil, "", fmt.Errorf("database not configured")
	}
	row, err := l.svcCtx.ParentBusinessInfoModel.FindOne(l.ctx, parentBusinessID)
	if err == model.ErrNotFound {
		return sql.NullString{}, nil, "", fmt.Errorf("parent business not found")
	}
	if err != nil {
		return sql.NullString{}, nil, "", err
	}
	name := strings.TrimSpace(row.BusinessName)
	if name == "" {
		name = strings.TrimSpace(providedName)
	}
	resolvedID := row.Id
	return sql.NullString{String: strings.TrimSpace(row.BusinessId), Valid: strings.TrimSpace(row.BusinessId) != ""}, &resolvedID, name, nil
}

func parentBusinessFromModel(row *model.ParentBusinessInfo) types.ParentBusiness {
	if row == nil {
		return types.ParentBusiness{}
	}
	return types.ParentBusiness{
		ID:           row.Id,
		BusinessID:   strings.TrimSpace(row.BusinessId),
		BusinessName: strings.TrimSpace(row.BusinessName),
		SpaceID:      strings.TrimSpace(row.SpaceId),
		SpaceName:    strings.TrimSpace(row.SpaceName),
		CreatedBy:    strings.TrimSpace(row.CreatedBy),
		UpdatedBy:    strings.TrimSpace(row.UpdatedBy),
		DateCreated:  toUnixTimestamp(row.DateCreated),
		DateUpdated:  toUnixTimestamp(row.DateUpdated),
	}
}
