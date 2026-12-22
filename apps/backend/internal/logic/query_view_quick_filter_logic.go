package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
)

const (
	quickFilterCombineAND = "AND"
	quickFilterCombineOR  = "OR"
	quickFilterNameSuffix = "副本"
	quickFilterNameMaxLen = 128
)

type QueryViewQuickFilterLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewQueryViewQuickFilterLogic(ctx context.Context, svcCtx *svc.ServiceContext) *QueryViewQuickFilterLogic {
	return &QueryViewQuickFilterLogic{ctx: ctx, svcCtx: svcCtx}
}

type CreateQueryViewQuickFilterRequest struct {
	Name         string          `json:"name"`
	CombineLogic string          `json:"combineLogic,omitempty"`
	Filter       json.RawMessage `json:"filter"`
}

type PatchQueryViewQuickFilterRequest struct {
	Name         *string          `json:"name,omitempty"`
	CombineLogic *string          `json:"combineLogic,omitempty"`
	Filter       *json.RawMessage `json:"filter,omitempty"`
}

type QueryViewQuickFilterEntity struct {
	ID           string          `json:"id"`
	ViewID       string          `json:"viewId"`
	Name         string          `json:"name"`
	CombineLogic string          `json:"combineLogic"`
	Filter       json.RawMessage `json:"filter"`
	CreatedBy    string          `json:"createdBy"`
	CreatedAt    int64           `json:"createdAt"`
	UpdatedAt    int64           `json:"updatedAt"`
}

type ListQueryViewQuickFiltersResponse struct {
	Items []QueryViewQuickFilterEntity `json:"items"`
}

func (l *QueryViewQuickFilterLogic) List(viewID string) (*ListQueryViewQuickFiltersResponse, error) {
	if err := l.ensureModel(); err != nil {
		return nil, err
	}
	view, currentUserID, err := l.loadReadableParentView(viewID)
	if err != nil {
		return nil, err
	}
	_ = currentUserID

	rows, err := l.svcCtx.QueryViewQuickFilterModel.ListByViewID(l.ctx, view.Id)
	if err != nil {
		return nil, err
	}
	items := make([]QueryViewQuickFilterEntity, 0, len(rows))
	for _, row := range rows {
		item, err := toQueryViewQuickFilterEntity(row, view.Entity)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return &ListQueryViewQuickFiltersResponse{Items: items}, nil
}

func (l *QueryViewQuickFilterLogic) Create(viewID string, req *CreateQueryViewQuickFilterRequest) (*QueryViewQuickFilterEntity, error) {
	if err := l.ensureModel(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}
	view, currentUserID, err := l.loadWritableParentView(viewID)
	if err != nil {
		return nil, err
	}

	name, combineLogic, filterJSON, err := validateCreateQuickFilterRequest(req)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	row := &model.QueryViewQuickFilter{
		Id:           uuid.New().String(),
		ViewId:       view.Id,
		Name:         name,
		CombineLogic: combineLogic,
		Filter:       requirementstatus.FilterForEntity(view.Entity, filterJSON),
		CreatedBy:    currentUserID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if _, err := l.svcCtx.QueryViewQuickFilterModel.Insert(l.ctx, row); err != nil {
		return nil, err
	}
	return toQueryViewQuickFilterEntity(row, view.Entity)
}

func (l *QueryViewQuickFilterLogic) Get(viewID, id string) (*QueryViewQuickFilterEntity, error) {
	if err := l.ensureModel(); err != nil {
		return nil, err
	}
	view, _, err := l.loadReadableParentView(viewID)
	if err != nil {
		return nil, err
	}
	row, err := l.svcCtx.QueryViewQuickFilterModel.FindOneByViewAndID(l.ctx, view.Id, id)
	if err != nil {
		return nil, err
	}
	return toQueryViewQuickFilterEntity(row, view.Entity)
}

func (l *QueryViewQuickFilterLogic) Patch(viewID, id string, req *PatchQueryViewQuickFilterRequest) (*QueryViewQuickFilterEntity, error) {
	if err := l.ensureModel(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}
	view, _, err := l.loadWritableParentView(viewID)
	if err != nil {
		return nil, err
	}
	row, err := l.svcCtx.QueryViewQuickFilterModel.FindOneByViewAndID(l.ctx, view.Id, id)
	if err != nil {
		return nil, err
	}

	changed := false
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("name is required")
		}
		if len([]rune(name)) > quickFilterNameMaxLen {
			return nil, fmt.Errorf("name must be at most %d characters", quickFilterNameMaxLen)
		}
		row.Name = name
		changed = true
	}
	if req.CombineLogic != nil {
		combineLogic, err := normalizeCombineLogic(*req.CombineLogic)
		if err != nil {
			return nil, err
		}
		row.CombineLogic = combineLogic
		changed = true
	}
	if req.Filter != nil {
		filterJSON, err := normalizeJSONRaw(*req.Filter, `{"logic":"AND","children":[]}`)
		if err != nil {
			return nil, fmt.Errorf("invalid filter: %w", err)
		}
		row.Filter = requirementstatus.FilterForEntity(view.Entity, filterJSON)
		changed = true
	}
	if !changed {
		return toQueryViewQuickFilterEntity(row, view.Entity)
	}

	row.UpdatedAt = time.Now().UTC()
	ret, err := l.svcCtx.QueryViewQuickFilterModel.Update(l.ctx, row)
	if err != nil {
		return nil, err
	}
	affected, _ := ret.RowsAffected()
	if affected == 0 {
		return nil, model.ErrNotFound
	}
	return toQueryViewQuickFilterEntity(row, view.Entity)
}

func (l *QueryViewQuickFilterLogic) Delete(viewID, id string) error {
	if err := l.ensureModel(); err != nil {
		return err
	}
	view, _, err := l.loadWritableParentView(viewID)
	if err != nil {
		return err
	}
	row, err := l.svcCtx.QueryViewQuickFilterModel.FindOneByViewAndID(l.ctx, view.Id, id)
	if err != nil {
		return err
	}
	ret, err := l.svcCtx.QueryViewQuickFilterModel.SoftDelete(l.ctx, row.Id, time.Now().UTC())
	if err != nil {
		return err
	}
	affected, _ := ret.RowsAffected()
	if affected == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (l *QueryViewQuickFilterLogic) Duplicate(viewID, id string) (*QueryViewQuickFilterEntity, error) {
	if err := l.ensureModel(); err != nil {
		return nil, err
	}
	view, currentUserID, err := l.loadWritableParentView(viewID)
	if err != nil {
		return nil, err
	}
	src, err := l.svcCtx.QueryViewQuickFilterModel.FindOneByViewAndID(l.ctx, view.Id, id)
	if err != nil {
		return nil, err
	}

	names, err := l.svcCtx.QueryViewQuickFilterModel.ListNamesByViewID(l.ctx, view.Id)
	if err != nil {
		return nil, err
	}
	dupName := nextQuickFilterDuplicateName(src.Name, names)
	if len([]rune(dupName)) > quickFilterNameMaxLen {
		return nil, fmt.Errorf("duplicated name exceeds %d characters", quickFilterNameMaxLen)
	}

	// 深拷贝 filter JSON，避免与源记录共享底层字节切片。
	filterJSON, err := normalizeJSONRaw(json.RawMessage(src.Filter), `{"logic":"AND","children":[]}`)
	if err != nil {
		return nil, fmt.Errorf("invalid source filter: %w", err)
	}

	now := time.Now().UTC()
	row := &model.QueryViewQuickFilter{
		Id:           uuid.New().String(),
		ViewId:       view.Id,
		Name:         dupName,
		CombineLogic: normalizeCombineLogicOrDefault(src.CombineLogic),
		Filter:       requirementstatus.FilterForEntity(view.Entity, filterJSON),
		CreatedBy:    currentUserID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if _, err := l.svcCtx.QueryViewQuickFilterModel.Insert(l.ctx, row); err != nil {
		return nil, err
	}
	return toQueryViewQuickFilterEntity(row, view.Entity)
}

func (l *QueryViewQuickFilterLogic) ensureModel() error {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil || l.svcCtx.QueryViewQuickFilterModel == nil {
		return fmt.Errorf("query view quick filter model not configured")
	}
	return nil
}

func (l *QueryViewQuickFilterLogic) loadReadableParentView(viewID string) (*model.QueryView, string, error) {
	viewLogic := NewQueryViewLogic(l.ctx, l.svcCtx)
	currentUserID, _, err := viewLogic.resolveCurrentUser()
	if err != nil {
		return nil, "", err
	}
	view, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, strings.TrimSpace(viewID))
	if err != nil {
		return nil, "", err
	}
	if err := viewLogic.ensureReadable(view, currentUserID); err != nil {
		return nil, "", err
	}
	return view, currentUserID, nil
}

func (l *QueryViewQuickFilterLogic) loadWritableParentView(viewID string) (*model.QueryView, string, error) {
	viewLogic := NewQueryViewLogic(l.ctx, l.svcCtx)
	currentUserID, _, err := viewLogic.resolveCurrentUser()
	if err != nil {
		return nil, "", err
	}
	view, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, strings.TrimSpace(viewID))
	if err != nil {
		return nil, "", err
	}
	if err := viewLogic.ensureWritable(view, currentUserID); err != nil {
		return nil, "", err
	}
	return view, currentUserID, nil
}

func validateCreateQuickFilterRequest(req *CreateQueryViewQuickFilterRequest) (name, combineLogic, filterJSON string, err error) {
	name = strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", "", fmt.Errorf("name is required")
	}
	if len([]rune(name)) > quickFilterNameMaxLen {
		return "", "", "", fmt.Errorf("name must be at most %d characters", quickFilterNameMaxLen)
	}
	combineLogic, err = normalizeCombineLogic(req.CombineLogic)
	if err != nil {
		return "", "", "", err
	}
	filterJSON, err = normalizeJSONRaw(req.Filter, `{"logic":"AND","children":[]}`)
	if err != nil {
		return "", "", "", fmt.Errorf("invalid filter: %w", err)
	}
	return name, combineLogic, filterJSON, nil
}

func normalizeCombineLogic(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return quickFilterCombineAND, nil
	}
	if value != quickFilterCombineAND && value != quickFilterCombineOR {
		return "", fmt.Errorf("combineLogic must be AND or OR")
	}
	return value, nil
}

func normalizeCombineLogicOrDefault(raw string) string {
	value, err := normalizeCombineLogic(raw)
	if err != nil {
		return quickFilterCombineAND
	}
	return value
}

func nextQuickFilterDuplicateName(sourceName string, existingNames []string) string {
	sourceName = strings.TrimSpace(sourceName)
	seen := make(map[string]struct{}, len(existingNames))
	for _, name := range existingNames {
		seen[strings.TrimSpace(name)] = struct{}{}
	}
	candidate := sourceName + quickFilterNameSuffix
	for {
		if _, ok := seen[candidate]; !ok {
			return candidate
		}
		candidate += quickFilterNameSuffix
	}
}

func toQueryViewQuickFilterEntity(row *model.QueryViewQuickFilter, entities ...string) (*QueryViewQuickFilterEntity, error) {
	if row == nil {
		return nil, model.ErrNotFound
	}
	filterJSON, err := normalizeJSONRaw(json.RawMessage(row.Filter), `{"logic":"AND","children":[]}`)
	if err != nil {
		return nil, fmt.Errorf("invalid filter: %w", err)
	}
	if len(entities) > 0 {
		filterJSON = requirementstatus.FilterForEntity(entities[0], filterJSON)
	}
	return &QueryViewQuickFilterEntity{
		ID:           row.Id,
		ViewID:       row.ViewId,
		Name:         row.Name,
		CombineLogic: normalizeCombineLogicOrDefault(row.CombineLogic),
		Filter:       json.RawMessage(filterJSON),
		CreatedBy:    row.CreatedBy,
		CreatedAt:    row.CreatedAt.UTC().Unix(),
		UpdatedAt:    row.UpdatedAt.UTC().Unix(),
	}, nil
}

func IsQueryViewQuickFilterNotFound(err error) bool {
	return errors.Is(err, model.ErrNotFound)
}
