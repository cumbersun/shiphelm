/*
 * @file internal/logic/query_view_save_as_logic.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/queryviews"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/requirementstatus"

	"github.com/google/uuid"
)

// SaveAsQueryViewRequest 视图另存为请求体。
// 业务配置从源视图读取；客户端只提交名称、scope 与权限字段。
type SaveAsQueryViewRequest struct {
	Management    *queryviews.Settings `json:"management,omitempty"`
	Filter        *json.RawMessage     `json:"filter,omitempty"`
	GroupBy       *json.RawMessage     `json:"groupBy,omitempty"`
	Sort          *json.RawMessage     `json:"sort,omitempty"`
	Columns       *[]string            `json:"columns,omitempty"`
	PageSize      *int                 `json:"pageSize,omitempty"`
	Name          string               `json:"name"`
	Scope         string               `json:"scope"`
	Visibility    string               `json:"visibility,omitempty"`
	ReadUserIDs   []string             `json:"readUserIds,omitempty"`
	WriteUserIDs  []string             `json:"writeUserIds,omitempty"`
	ReadGroupIds  []string             `json:"readGroupIds,omitempty"`
	WriteGroupIds []string             `json:"writeGroupIds,omitempty"`
}

// SaveAsQueryViewResponse 另存结果：新视图 + 已拷贝的快捷筛选（viewId 均为新视图）。
type SaveAsQueryViewResponse struct {
	QueryViewEntity
	QuickFilters []QueryViewQuickFilterEntity `json:"quickFilters"`
}

// SaveAs 以 sourceViewID 为源另存新视图，并在同一事务内深拷贝快捷筛选。
func (l *QueryViewLogic) SaveAs(sourceViewID string, req *SaveAsQueryViewRequest) (*SaveAsQueryViewResponse, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return nil, fmt.Errorf("query view model not configured")
	}
	if l.svcCtx.QueryViewQuickFilterModel == nil {
		return nil, fmt.Errorf("query view quick filter model not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}

	if err := validateSaveAsQueryViewRequest(req); err != nil {
		return nil, err
	}

	currentUserID, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
	if err != nil {
		return nil, err
	}

	sourceViewID = strings.TrimSpace(sourceViewID)
	if sourceViewID == "" {
		return nil, fmt.Errorf("viewId is required")
	}

	// 源视图必须存在（FindOne 含 deleted_at is null）；不存在直接失败。
	source, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, sourceViewID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if source == nil || strings.TrimSpace(source.Id) == "" {
		return nil, model.ErrNotFound
	}
	// 另存只需能读源视图（不必可写）；不可读则禁止基于该源复制配置/快捷筛选。
	if err := l.ensureReadable(source, currentUserID); err != nil {
		return nil, err
	}

	// Reuse source settings after verifying source readability.
	if l.svcCtx.DefaultDB != nil {
		settings, _, e := l.managedPermissions(source, nil)
		if e != nil {
			return nil, e
		}
		if req.Management == nil && settings != nil {
			req.Management = settings
		}
	}
	// 以下校验针对「新视图」请求体，与源视图 ACL 无关（权限独立、不抄源 members）。
	// scope=space + visibility=custom 时必须指定可读成员/群组，规则与 Create 一致。
	if req.Scope == "space" && req.Visibility == "custom" && !hasSpecifiedReadMembers(req.ReadUserIDs, req.ReadGroupIds, req.WriteUserIDs, req.WriteGroupIds, readBusinessIDs(req.Management)) {
		return nil, fmt.Errorf(errCustomVisibilityMembersRequired)
	}
	// scope 由用户自选，可不等于源；但 spaceId 仍从源视图继承（请求体不传）。
	// 另存到空间时，副本继承已通过可读校验的源视图所属空间。
	if req.Scope == "space" {
		if !source.SpaceId.Valid || strings.TrimSpace(source.SpaceId.String) == "" {
			return nil, fmt.Errorf("source view spaceId is required when scope=space")
		}
	}

	sourceQuickFilters, err := l.svcCtx.QueryViewQuickFilterModel.ListByViewID(l.ctx, source.Id)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	newViewID := uuid.NewString()
	newView := &model.QueryView{
		Id:         newViewID,
		Name:       req.Name,
		Entity:     source.Entity,
		Scope:      req.Scope,
		Visibility: req.Visibility,
		SpaceId:    source.SpaceId,
		Filter:     requirementstatus.FilterForEntity(source.Entity, source.Filter),
		GroupBy:    source.GroupBy,
		Sort:       source.Sort,
		Columns:    source.Columns,
		FixedLeft:  source.FixedLeft,
		PageSize:   source.PageSize,
		CreatedBy:  currentUserID,
		CreatedAt:  now,
		UpdatedAt:  now,
		DeletedAt:  sql.NullTime{},
	}

	// A client may snapshot its unsaved configuration into the new view; never write the source.
	if req.Filter != nil {
		newView.Filter, err = normalizeJSONRaw(*req.Filter, "{}")
		if err != nil {
			return nil, err
		}
	}
	if req.GroupBy != nil {
		newView.GroupBy, err = normalizeJSONRaw(*req.GroupBy, "[]")
		if err != nil {
			return nil, err
		}
	}
	if req.Sort != nil {
		newView.Sort, err = normalizeJSONRaw(*req.Sort, "[]")
		if err != nil {
			return nil, err
		}
	}
	if req.Columns != nil {
		newView.Columns, err = normalizeJSONValue(*req.Columns, "[]")
		if err != nil {
			return nil, err
		}
	}
	if req.PageSize != nil {
		newView.PageSize = normalizeViewPageSize(*req.PageSize)
	}
	// 成员仅来自请求体，绝不拷贝源视图 ACL。
	members := l.buildQueryViewMembers(
		newViewID,
		currentUserID,
		now,
		req.ReadUserIDs,
		req.WriteUserIDs,
		req.ReadGroupIds,
		req.WriteGroupIds,
	)

	clonedQuickFilters := cloneQuickFiltersForNewView(sourceQuickFilters, newViewID, currentUserID, now, source.Entity)

	if req.Management != nil {
		if err := req.Management.Validate(); err != nil {
			return nil, err
		}
		if err := l.managementStore().ValidateReadBusinesses(l.ctx, source.SpaceId.String, req.Management.ReadBusinessIDs); err != nil {
			return nil, err
		}
		// Readability is checked above. Retain fixed membership and validate archive destination.
		settings, _, e := l.managedPermissions(source, nil)
		if e != nil {
			return nil, e
		}
		if settings != nil {
			queryviews.PreserveSourceSpaces(req.Management, *settings)
			if !slices.Equal(queryviews.SourceSpaces(*req.Management, nil), queryviews.SourceSpaces(*settings, nil)) {
				return nil, fmt.Errorf("另存视图必须保留原数据源空间")
			}
			req.Management.SourceSpaceID = settings.SourceSpaceID
			req.Management.SourceSpaceIDs = settings.SourceSpaceIDs
			req.Management.ViewType = settings.ViewType
			if e = l.validateAddedManagementItems(source, *settings, *req.Management); e != nil {
				return nil, e
			}
		}
		a, e := l.managementActor()
		if e != nil {
			return nil, e
		}
		if req.Management.FolderID != "" {
			f, e := l.managementStore().Folder(l.ctx, req.Management.FolderID)
			if e != nil {
				return nil, e
			}
			if !queryviews.CanReadFolder(a, f) {
				if settings == nil || req.Management.FolderID != settings.FolderID {
					return nil, queryviews.ErrForbidden
				}
				req.Management.FolderID = ""
			}

			if f.SpaceID != source.SpaceId.String {
				return nil, fmt.Errorf("所属文件夹必须位于视图所属空间")
			}
		}
		spaces := []string{}
		if l.svcCtx.ViewSpacesModel != nil {
			spaces, err = l.svcCtx.ViewSpacesModel.FindByViewID(l.ctx, source.Id)
			if err != nil {
				return nil, err
			}
		}
		if len(spaces) == 0 && source.SpaceId.Valid {
			spaces = []string{source.SpaceId.String}
		}
		writer, ok := l.svcCtx.QueryViewModel.(interface {
			CreateManagedWithMembersAndQuickFilters(context.Context, *model.QueryView, []*model.QueryViewMembers, []*model.QueryViewQuickFilter, string, string, []string) error
		})
		if !ok {
			return nil, fmt.Errorf("managed view storage is not configured")
		}
		raw, e := json.Marshal(req.Management)
		if e != nil {
			return nil, e
		}
		if e = writer.CreateManagedWithMembersAndQuickFilters(l.ctx, newView, members, clonedQuickFilters, req.Management.FolderID, string(raw), spaces); e != nil {
			return nil, e
		}
	} else if err := l.svcCtx.QueryViewModel.CreateWithMembersAndQuickFilters(l.ctx, newView, members, clonedQuickFilters); err != nil {
		return nil, err
	}

	dto, err := l.toQueryViewEntity(newView, members, currentUserID)
	if err != nil {
		return nil, err
	}
	dto.EnableWrite = true

	quickFilterEntities := make([]QueryViewQuickFilterEntity, 0, len(clonedQuickFilters))
	for _, row := range clonedQuickFilters {
		item, err := toQueryViewQuickFilterEntity(row, source.Entity)
		if err != nil {
			return nil, err
		}
		quickFilterEntities = append(quickFilterEntities, *item)
	}

	return &SaveAsQueryViewResponse{
		QueryViewEntity: dto,
		QuickFilters:    quickFilterEntities,
	}, nil
}

// validateSaveAsQueryViewRequest 独立校验另存为请求体（不依赖源视图）。
func validateSaveAsQueryViewRequest(req *SaveAsQueryViewRequest) error {
	if req == nil {
		return fmt.Errorf("request is required")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Scope = strings.TrimSpace(req.Scope)
	req.Visibility = strings.ToLower(strings.TrimSpace(req.Visibility))

	if req.Name == "" {
		return fmt.Errorf("name is required")
	}
	if req.Scope != "personal" && req.Scope != "space" {
		return fmt.Errorf("scope must be personal or space")
	}
	if req.Visibility == "" {
		req.Visibility = "custom"
	}
	if req.Visibility != "custom" && req.Visibility != "all" {
		return fmt.Errorf("visibility must be custom or all")
	}
	return nil
}

// cloneQuickFiltersForNewView 深拷贝快捷筛选到新视图；view_id 必须是 newViewID，绝不能沿用源 view_id。
// 源无快捷筛选时返回空切片（不是 nil），保证另存结果也没有快捷筛选。
func cloneQuickFiltersForNewView(
	source []*model.QueryViewQuickFilter,
	newViewID, createdBy string,
	now time.Time,
	entities ...string,
) []*model.QueryViewQuickFilter {
	newViewID = strings.TrimSpace(newViewID)
	out := make([]*model.QueryViewQuickFilter, 0, len(source))
	if newViewID == "" {
		return out
	}
	nextCreatedAt := now
	for _, src := range source {
		if src == nil {
			continue
		}
		filterCopy := strings.TrimSpace(src.Filter)
		if filterCopy == "" {
			filterCopy = `{"logic":"AND","children":[]}`
		} else {
			// 深拷贝 JSON 文本，避免与源记录共享底层引用语义上的耦合。
			filterCopy = string(append([]byte(nil), filterCopy...))
		}
		if len(entities) > 0 {
			filterCopy = requirementstatus.FilterForEntity(entities[0], filterCopy)
		}
		out = append(out, &model.QueryViewQuickFilter{
			Id:           uuid.NewString(),
			ViewId:       newViewID,
			Name:         src.Name,
			CombineLogic: normalizeCombineLogicOrDefault(src.CombineLogic),
			Filter:       filterCopy,
			CreatedBy:    createdBy,
			CreatedAt:    nextCreatedAt,
			UpdatedAt:    nextCreatedAt,
			DeletedAt:    sql.NullTime{},
		})
		nextCreatedAt = nextCreatedAt.Add(time.Second)
	}
	return out
}
