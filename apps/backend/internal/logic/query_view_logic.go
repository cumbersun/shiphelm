/*
 * @file internal/logic/query_view_logic.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner jecky, totoro-wbe
 */
package logic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type CreateQueryViewRequest struct {
	Management *queryviews.Settings `json:"management,omitempty"`
	Name       string               `json:"name"`
	Entity     string               `json:"entity"`
	Scope      string               `json:"scope"`
	Visibility string               `json:"visibility,omitempty"`
	SpaceID    string               `json:"spaceId,omitempty"`
	SpaceIDs   []string             `json:"spaceIds,omitempty"`
	Filter     json.RawMessage      `json:"filter"`
	GroupBy    json.RawMessage      `json:"groupBy,omitempty"`
	Sort       json.RawMessage      `json:"sort,omitempty"`
	Columns    []string             `json:"columns,omitempty"`
	PageSize   int                  `json:"pageSize,omitempty"`
	FixedLeft  *[]string            `json:"fixedLeft,omitempty"`
	// ReadUserIDs / WriteUserIDs 仅用于 scope=space 的协作者授权。
	// 若同一 userId 同时存在于两者，最终权限以 write 为准。
	ReadUserIDs   []string `json:"readUserIds,omitempty"`
	WriteUserIDs  []string `json:"writeUserIds,omitempty"`
	ReadGroupIds  []string `json:"readGroupIds,omitempty"`
	WriteGroupIds []string `json:"writeGroupIds,omitempty"`
}

type QueryViewEntity struct {
	Management  *queryviews.Settings          `json:"management,omitempty"`
	Permissions *queryviews.Permissions       `json:"permissions,omitempty"`
	FixedLeft   *[]string                     `json:"fixedLeft,omitempty"`
	ID          string                        `json:"id"`
	Name        string                        `json:"name"`
	Entity      string                        `json:"entity"`
	Scope       string                        `json:"scope"`
	Visibility  string                        `json:"visibility"`
	SpaceID     string                        `json:"spaceId,omitempty"`
	SpaceIDs    []string                      `json:"spaceIds,omitempty"`
	EnableWrite bool                          `json:"enableWrite"`
	Creator     types.LifecycleProjectOwner   `json:"creator"`
	Filter      json.RawMessage               `json:"filter"`
	FilterData  *QueryViewFilterData          `json:"filterData,omitempty"`
	GroupBy     json.RawMessage               `json:"groupBy,omitempty"`
	Sort        json.RawMessage               `json:"sort,omitempty"`
	Columns     []string                      `json:"columns,omitempty"`
	PageSize    int                           `json:"pageSize"`
	ReadUsers   []types.LifecycleProjectOwner `json:"readUsers,omitempty"`
	WriteUsers  []types.LifecycleProjectOwner `json:"writeUsers,omitempty"`
	ReadGroups  []QueryViewGroupInfo          `json:"readGroups,omitempty"`
	WriteGroups []QueryViewGroupInfo          `json:"writeGroups,omitempty"`
	CreatedBy   string                        `json:"created_by"`
	CreatedAt   time.Time                     `json:"createdAt"`
	UpdatedAt   time.Time                     `json:"updatedAt"`
}

// QueryViewFilterData 前端渲染用展开信息，与 filter 中的 ID 对应。
type QueryViewFilterData struct {
	ScopePerson []types.LifecycleProjectOwner `json:"scopePerson,omitempty"`
	ScopeGroup  []QueryViewGroupInfo          `json:"scopeGroup,omitempty"`
}

// QueryViewGroupInfo 群组展开信息。
type QueryViewGroupInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MemberCount int    `json:"memberCount"`
}

type ListQueryViewsRequest struct {
	Entity         string `json:"entity"`
	ExcludedEntity string `json:"-"`
	Scope          string `json:"scope"`
	SpaceID        string `json:"spaceId,omitempty"`
	Tab            string `json:"tab,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	Page           int    `json:"page,omitempty"`
	PageSize       int    `json:"pageSize,omitempty"`
	OmitPinned     bool   `json:"omitPinned,omitempty"`
}

type PinnedViewEntity struct {
	QueryViewEntity
	IsPinned bool       `json:"isPinned"`
	PinnedAt *time.Time `json:"pinnedAt,omitempty"`
}

type ListQueryViewsResponse struct {
	List        []QueryViewEntity  `json:"list"`
	PinnedViews []PinnedViewEntity `json:"pinnedViews"`
	Page        int                `json:"page"`
	PageSize    int                `json:"pageSize"`
	Total       int64              `json:"total"`
}

type PatchQueryViewRequest struct {
	Management    *queryviews.Settings `json:"management,omitempty"`
	Name          *string              `json:"name"`
	Entity        *string              `json:"entity"`
	Scope         *string              `json:"scope"`
	Visibility    *string              `json:"visibility"`
	SpaceID       *string              `json:"spaceId"`
	SpaceIDs      *[]string            `json:"spaceIds"`
	Filter        *json.RawMessage     `json:"filter"`
	GroupBy       *json.RawMessage     `json:"groupBy"`
	Sort          *json.RawMessage     `json:"sort"`
	Columns       *[]string            `json:"columns"`
	PageSize      *int                 `json:"pageSize"`
	ReadUserIDs   *[]string            `json:"readUserIds"`
	WriteUserIDs  *[]string            `json:"writeUserIds"`
	ReadGroupIds  *[]string            `json:"readGroupIds"`
	WriteGroupIds *[]string            `json:"writeGroupIds"`
	FixedLeft     *[]string            `json:"fixedLeft"`
}

type QueryViewLogic struct {
	listManagement       *queryViewListManagement
	managementOnce       sync.Once
	managementActorValue queryviews.Actor
	managementErr        error
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

const errCustomVisibilityMembersRequired = "非个人视图选择非公开时请添加指定成员"

func NewQueryViewLogic(ctx context.Context, svcCtx *svc.ServiceContext) *QueryViewLogic {
	return &QueryViewLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *QueryViewLogic) Create(req *CreateQueryViewRequest) (*QueryViewEntity, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return nil, fmt.Errorf("query view model not configured")
	}

	currentUserID, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
	if err != nil {
		return nil, err
	}

	if err := validateCreateQueryViewRequest(req); err != nil {
		return nil, err
	}

	filterJSON, err := normalizeJSONRaw(req.Filter, "{}")
	if err != nil {
		return nil, fmt.Errorf("invalid filter: %w", err)
	}
	filterJSON = requirementstatus.FilterForEntity(req.Entity, filterJSON)
	if enriched, _, _, enrichErr := l.enrichQueryViewFilterDicts(req.Entity, filterJSON); enrichErr != nil {
		return nil, enrichErr
	} else {
		filterJSON = enriched
	}
	groupByJSON, err := normalizeJSONRaw(req.GroupBy, "[]")
	if err != nil {
		return nil, fmt.Errorf("invalid groupBy: %w", err)
	}
	sortJSON, err := normalizeJSONRaw(req.Sort, "[]")
	if err != nil {
		return nil, fmt.Errorf("invalid sort: %w", err)
	}
	columnsJSON, err := normalizeJSONValue(req.Columns, "[]")
	if err != nil {
		return nil, fmt.Errorf("invalid columns: %w", err)
	}

	now := time.Now().UTC()
	view := &model.QueryView{
		Id:         uuid.NewString(),
		Name:       req.Name,
		Entity:     req.Entity,
		Scope:      req.Scope,
		Visibility: req.Visibility,
		Filter:     filterJSON,
		GroupBy:    groupByJSON,
		Sort:       sortJSON,
		Columns:    columnsJSON,
		FixedLeft:  resolveManagedFixedLeft(req.FixedLeft, req.Management, "null", req.Columns),
		PageSize:   normalizeViewPageSize(req.PageSize),
		CreatedBy:  currentUserID,
		CreatedAt:  now,
		UpdatedAt:  now,
		DeletedAt:  sql.NullTime{},
	}
	// spaceIds 写入：第一个值存入 query_views.space_id，同时写入 view_spaces 关联表
	targetSpaceIDs := req.SpaceIDs
	if len(targetSpaceIDs) == 0 && strings.TrimSpace(req.SpaceID) != "" {
		targetSpaceIDs = []string{req.SpaceID}
	}
	if len(targetSpaceIDs) > 0 {
		view.SpaceId = sql.NullString{String: targetSpaceIDs[0], Valid: true}
	}
	if req.Management != nil && req.SpaceID != "" {
		view.SpaceId = sql.NullString{String: req.SpaceID, Valid: true}
	}

	// UID/Group 权限合并规则（Create/Patch 共用）：
	// 1) readUserIDs 与 writeUserIDs 都会入库到 query_view_members
	// 2) 同一 UID 同时出现在两者时，最终权限以 write 为准（覆盖 read）
	// 3) 这里是"授权写入规则"，不等同于返回 DTO 时 readUsers/writeUsers 的展示拆分规则
	// 4) personal 视图成员授权立即生效；未指定成员时仅创建者可见。
	if req.Scope == "space" && req.Visibility == "custom" && !hasSpecifiedReadMembers(req.ReadUserIDs, req.ReadGroupIds, req.WriteUserIDs, req.WriteGroupIds, readBusinessIDs(req.Management)) {
		return nil, fmt.Errorf(errCustomVisibilityMembersRequired)
	}
	members := l.buildQueryViewMembers(view.Id, currentUserID, now, req.ReadUserIDs, req.WriteUserIDs, req.ReadGroupIds, req.WriteGroupIds)
	if len(targetSpaceIDs) > 0 {
		if err := l.validateSpaceIDsAccess(targetSpaceIDs); err != nil {
			return nil, err
		}
	}
	// Resource calendars use the legacy, unfiled schedule-view contract. Space
	// access is checked above; folder creation roles apply to managed views only.
	unfiledSchedule := view.Entity == "schedule" && req.Management == nil && strings.TrimSpace(view.SpaceId.String) != ""
	if !unfiledSchedule {
		if err := l.validateViewCreation(view.Scope, view.SpaceId.String, req.Management); err != nil {
			return nil, err
		}
	}
	if req.Management != nil && utf8.RuneCountInString(req.Name) > 50 {
		return nil, fmt.Errorf("视图名称最多 50 字")
	}
	if req.Management != nil {
		if err := l.validateManagementCreate(req.Management, view.SpaceId.String); err != nil {
			return nil, err
		}
		if err := l.createManaged(view, members, req.Management, targetSpaceIDs); err != nil {
			return nil, err
		}
	} else if err := l.svcCtx.QueryViewModel.CreateWithMembers(l.ctx, view, members); err != nil {
		return nil, err
	}

	// 写入 view_spaces 关联表
	if req.Management == nil && len(targetSpaceIDs) > 0 && l.svcCtx.ViewSpacesModel != nil {
		if err := l.validateSpaceIDsAccess(targetSpaceIDs); err != nil {
			return nil, err
		}
		if err := l.svcCtx.ViewSpacesModel.BatchReplace(l.ctx, view.Id, targetSpaceIDs); err != nil {
			return nil, err
		}
	}

	readUsers, writeUsers, readGroups, writeGroups := l.resolveMemberOwners(members)
	creator := l.resolveViewCreator(view.CreatedBy)

	entity := &QueryViewEntity{
		ID:          view.Id,
		Name:        view.Name,
		Entity:      view.Entity,
		Scope:       view.Scope,
		Visibility:  view.Visibility,
		SpaceID:     view.SpaceId.String,
		SpaceIDs:    targetSpaceIDs,
		EnableWrite: true,
		Creator:     creator,
		Filter:      json.RawMessage(filterJSON),
		GroupBy:     json.RawMessage(groupByJSON),
		Sort:        json.RawMessage(sortJSON),
		Columns:     req.Columns,
		FixedLeft:   decodeViewFixedLeft(view.FixedLeft),
		PageSize:    view.PageSize,
		ReadUsers:   readUsers,
		WriteUsers:  writeUsers,
		ReadGroups:  readGroups,
		WriteGroups: writeGroups,
		CreatedBy:   view.CreatedBy,
		CreatedAt:   view.CreatedAt,
		UpdatedAt:   view.UpdatedAt,
	}
	if err := l.enrichManagement(entity, view, members); err != nil {
		return nil, err
	}
	return entity, nil
}

func (l *QueryViewLogic) List(req *ListQueryViewsRequest) (*ListQueryViewsResponse, error) {
	if err := ensureQueryViewListSpace(req); err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return nil, fmt.Errorf("query view model not configured")
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	currentUserID, _, err := l.resolveCurrentUser()
	if err != nil {
		return nil, err
	}

	filter := model.QueryViewListFilter{
		Entity:          strings.TrimSpace(req.Entity),
		ExcludedEntity:  strings.TrimSpace(req.ExcludedEntity),
		SpaceID:         spaceID,
		Keyword:         strings.TrimSpace(req.Keyword),
		PinnedByUserID:  currentUserID,
		PersonalOwnerID: currentUserID,
		Page:            req.Page,
		PageSize:        req.PageSize,
	}

	if err := l.validateSpaceAccess(filter.SpaceID); err != nil {
		return nil, err
	}

	// tab=mine：严格只查当前用户创建的视图。
	// 不传 tab + 系统管理员：不设 CreatedBy/ReadableViewIDs，返回该 space 下空间视图及自己创建或获授权的个人视图。
	// 不传 tab + 普通用户：ReadableViews = visibility=all OR created_by=me OR 显式授权（含群组展开）。
	if strings.EqualFold(req.Tab, "mine") {
		filter.CreatedBy = currentUserID
	} else {
		if err := l.applyReadableListFilter(&filter, currentUserID); err != nil {
			return nil, err
		}
	}

	rows, total, err := l.svcCtx.QueryViewModel.List(l.ctx, filter)
	if err != nil {
		return nil, err
	}

	viewIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		viewIDs = append(viewIDs, row.Id)
	}
	if err := l.preloadListManagement(viewIDs); err != nil {
		return nil, err
	}
	defer func() { l.listManagement = nil }()
	memberMap, err := l.queryViewMembersByViewID(viewIDs)
	if err != nil {
		return nil, err
	}

	// --- 聚合预解析：filter dicts ---
	missingEntries := make([]viewMissingEntry, 0, len(rows))
	for _, row := range rows {
		missingEntries = append(missingEntries, viewMissingEntry{
			ViewID:    row.Id,
			Entity:    row.Entity,
			FilterRaw: row.Filter,
		})
	}
	missingByKind, viewMissing := collectAllMissingFilterDictIDs(missingEntries)
	resolved, err := l.resolveFilterDictsBatch(missingByKind)
	if err != nil {
		return nil, err
	}

	// --- 聚合预解析：creator 信息 ---
	creatorIDs := make([]string, 0, len(rows))
	seenCreator := make(map[string]struct{})
	for _, row := range rows {
		if _, ok := seenCreator[row.CreatedBy]; ok {
			continue
		}
		seenCreator[row.CreatedBy] = struct{}{}
		creatorIDs = append(creatorIDs, row.CreatedBy)
	}
	creatorMap := l.resolveProjectOwnersBatch(creatorIDs)

	// --- 聚合预解析：成员用户信息 ---
	allUniqueUserIDs := l.collectAllUniqueUserIDs(memberMap)
	userOwnerMap := l.resolveProjectOwnersBatch(allUniqueUserIDs)

	// --- 并发 DTO 转换 ---
	items := make([]QueryViewEntity, len(rows))
	const maxConcurrent = 8
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error

	for i, row := range rows {
		i, row := i, row
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			dto, err := l.toQueryViewEntityWithPreResolved(
				row, memberMap[row.Id], currentUserID,
				viewMissing[row.Id], resolved,
				creatorMap, userOwnerMap,
			)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
				return
			}
			items[i] = dto
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	// 查询当前用户的置顶视图
	pinnedViews := []PinnedViewEntity{}
	if !req.OmitPinned {
		pinnedViews, err = l.queryPinnedViews(currentUserID)
		if err != nil {
			return nil, err
		}
	}

	return &ListQueryViewsResponse{
		List:        items,
		PinnedViews: pinnedViews,
		Page:        page,
		PageSize:    pageSize,
		Total:       total,
	}, nil
}

func (l *QueryViewLogic) queryPinnedViews(userID string) ([]PinnedViewEntity, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewPinsModel == nil {
		return []PinnedViewEntity{}, nil
	}
	pinRows, err := l.svcCtx.QueryViewPinsModel.ListPinnedViews(l.ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(pinRows) == 0 {
		return []PinnedViewEntity{}, nil
	}

	// 批量查询置顶视图的详情
	viewIDs := make([]string, 0, len(pinRows))
	for _, pin := range pinRows {
		viewIDs = append(viewIDs, pin.ViewId)
	}
	memberMap, err := l.queryViewMembersByViewID(viewIDs)
	if err != nil {
		return nil, err
	}

	result := make([]PinnedViewEntity, 0, len(pinRows))
	for _, pin := range pinRows {
		row, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, pin.ViewId)
		if err != nil {
			continue
		}
		if err := l.ensureReadable(row, userID); err != nil {
			continue
		}
		dto, err := l.toQueryViewEntity(row, memberMap[pin.ViewId], userID)
		if err != nil {
			continue
		}
		pinnedAt := pin.PinnedAt
		result = append(result, PinnedViewEntity{
			QueryViewEntity: dto,
			IsPinned:        true,
			PinnedAt:        &pinnedAt,
		})
	}
	return result, nil
}

// SetPin 置顶/取消置顶视图。pinned=true 置顶，pinned=false 取消置顶。
func (l *QueryViewLogic) SetPin(id string, pinned bool) error {
	if l.svcCtx == nil || l.svcCtx.QueryViewPinsModel == nil {
		return fmt.Errorf("query view pins model not configured")
	}
	currentUserID, _, err := l.resolveCurrentUser()
	if err != nil {
		return err
	}

	row, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	// 置顶只需有读权限即可
	if err := l.ensureReadable(row, currentUserID); err != nil {
		return err
	}

	if pinned {
		exists, err := l.svcCtx.QueryViewPinsModel.Exists(l.ctx, currentUserID, row.Id)
		if err != nil {
			return err
		}
		if exists {
			return nil // 幂等
		}
		pin := &model.QueryViewPin{
			Id:        uuid.NewString(),
			UserId:    currentUserID,
			ViewId:    row.Id,
			PinnedAt:  time.Now().UTC(),
			CreatedAt: time.Now().UTC(),
		}
		return l.svcCtx.QueryViewPinsModel.Insert(l.ctx, pin)
	}

	// 取消置顶
	return l.svcCtx.QueryViewPinsModel.DeleteByViewID(l.ctx, currentUserID, row.Id)
}

func (l *QueryViewLogic) Get(id string) (*QueryViewEntity, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return nil, fmt.Errorf("query view model not configured")
	}
	currentUserID, _, err := l.resolveCurrentUser()
	if err != nil {
		return nil, err
	}

	row, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if err := l.ensureReadable(row, currentUserID); err != nil {
		return nil, err
	}
	members, err := l.loadMembersByViewID(row.Id)
	if err != nil {
		return nil, err
	}
	dto, err := l.toQueryViewEntity(row, members, currentUserID)
	if err != nil {
		return nil, err
	}
	return &dto, nil
}

func (l *QueryViewLogic) Patch(id string, req *PatchQueryViewRequest) (*QueryViewEntity, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return nil, fmt.Errorf("query view model not configured")
	}
	currentUserID, _, err := l.resolveCurrentUser()
	if err != nil {
		return nil, err
	}

	row, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if err := l.ensureWritable(row, currentUserID); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("invalid request")
	}
	managed := req.Management != nil
	if l.svcCtx.DefaultDB != nil {
		members, e := l.loadMembersByViewID(row.Id)
		if e != nil {
			return nil, e
		}
		_, p, e := l.managedPermissions(row, members)
		if e != nil {
			return nil, e
		}
		if p != nil {
			managed = true
			infoChanged := req.Name != nil || req.Scope != nil || req.Visibility != nil || req.SpaceIDs != nil || req.SpaceID != nil || req.ReadUserIDs != nil || req.WriteUserIDs != nil || req.ReadGroupIds != nil || req.WriteGroupIds != nil
			if infoChanged && !p.CanEditInfo {
				return nil, ErrPermUserGroupSpace
			}
			if req.Entity != nil && *req.Entity != row.Entity {
				return nil, fmt.Errorf("数据源创建后不可修改")
			}
		}
	}
	if managed && req.SpaceID != nil && strings.TrimSpace(*req.SpaceID) != row.SpaceId.String {
		return nil, fmt.Errorf("视图所属空间不可修改")
	}
	originScope := strings.TrimSpace(row.Scope)
	originVisibility := strings.TrimSpace(row.Visibility)
	membersChanged := req.ReadUserIDs != nil || req.WriteUserIDs != nil || req.ReadGroupIds != nil || req.WriteGroupIds != nil
	visibilityChanged := req.Visibility != nil

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if req.Management != nil && utf8.RuneCountInString(name) > 50 {
			return nil, fmt.Errorf("视图名称最多 50 字")
		}
		if name == "" {
			return nil, fmt.Errorf("name is required")
		}
		row.Name = name
	}
	if req.Entity != nil {
		entity := strings.TrimSpace(*req.Entity)
		if entity == "" {
			return nil, fmt.Errorf("entity is required")
		}
		row.Entity = entity
	}
	if req.Scope != nil {
		scope := strings.TrimSpace(*req.Scope)
		if scope != "personal" && scope != "space" {
			return nil, fmt.Errorf("scope must be personal or space")
		}
		if scope == "space" && row.Scope != "space" {
			if l.svcCtx.DefaultDB == nil {
				return nil, queryviews.ErrForbidden
			}
			settings := req.Management
			if settings == nil {
				current, err := l.listSettings(row.Id)
				if err != nil {
					return nil, err
				}
				settings = &current
			}
			if err := l.validateViewCreation(scope, row.SpaceId.String, settings); err != nil {
				return nil, err
			}
		}
		row.Scope = scope
	}
	if req.Visibility != nil {
		visibility := strings.ToLower(strings.TrimSpace(*req.Visibility))
		if visibility != "custom" && visibility != "all" {
			return nil, fmt.Errorf("visibility must be custom or all")
		}
		row.Visibility = visibility
	}
	if strings.TrimSpace(row.Visibility) == "" {
		row.Visibility = "custom"
	}
	// spaceIds 更新：同步更新 query_views.space_id（取第一个值）和 view_spaces 关联表
	spaceIDsChanged := req.SpaceIDs != nil
	if spaceIDsChanged {
		targetSpaceIDs := *req.SpaceIDs
		// 过滤空值
		cleanIDs := make([]string, 0, len(targetSpaceIDs))
		for _, sid := range targetSpaceIDs {
			if sid = strings.TrimSpace(sid); sid != "" {
				cleanIDs = append(cleanIDs, sid)
			}
		}
		if len(cleanIDs) == 0 && strings.TrimSpace(row.Scope) == "space" {
			return nil, fmt.Errorf("spaceIds 不能为空 when scope=space")
		}
		if err := l.validateSpaceIDsAccess(cleanIDs); err != nil {
			return nil, err
		}
		// 更新 query_views.space_id
		if !managed {
			if len(cleanIDs) > 0 {
				row.SpaceId = sql.NullString{String: cleanIDs[0], Valid: true}
			} else {
				row.SpaceId = sql.NullString{}
			}
		}
		// 更新 view_spaces 关联表
		if req.Management == nil && l.svcCtx.ViewSpacesModel != nil {
			if err := l.svcCtx.ViewSpacesModel.BatchReplace(l.ctx, row.Id, cleanIDs); err != nil {
				return nil, err
			}
		}
	}

	targetSpaceID := ""
	if row.SpaceId.Valid {
		targetSpaceID = strings.TrimSpace(row.SpaceId.String)
	}
	if row.Scope == "space" {
		if targetSpaceID == "" {
			return nil, fmt.Errorf("spaceId is required when scope=space")
		}
		if err := l.validateSpaceAccess(targetSpaceID); err != nil {
			return nil, err
		}
		if err := l.validateSpaceExists(targetSpaceID); err != nil {
			return nil, err
		}
	}

	if req.Filter != nil {
		filterJSON, err := normalizeJSONRaw(*req.Filter, "{}")
		if err != nil {
			return nil, fmt.Errorf("invalid filter: %w", err)
		}
		entityForDicts := row.Entity
		if req.Entity != nil && strings.TrimSpace(*req.Entity) != "" {
			entityForDicts = strings.TrimSpace(*req.Entity)
		}
		filterJSON = requirementstatus.FilterForEntity(entityForDicts, filterJSON)
		if enriched, _, _, enrichErr := l.enrichQueryViewFilterDicts(entityForDicts, filterJSON); enrichErr != nil {
			return nil, enrichErr
		} else {
			filterJSON = enriched
		}
		row.Filter = filterJSON
	}
	if req.GroupBy != nil {
		groupByJSON, err := normalizeJSONRaw(*req.GroupBy, "[]")
		if err != nil {
			return nil, fmt.Errorf("invalid groupBy: %w", err)
		}
		row.GroupBy = groupByJSON
	}
	if req.Sort != nil {
		sortJSON, err := normalizeJSONRaw(*req.Sort, "[]")
		if err != nil {
			return nil, fmt.Errorf("invalid sort: %w", err)
		}
		row.Sort = sortJSON
	}
	if req.Columns != nil {
		columnsJSON, err := normalizeJSONValue(*req.Columns, "[]")
		if err != nil {
			return nil, fmt.Errorf("invalid columns: %w", err)
		}
		row.Columns = columnsJSON
	}
	if req.FixedLeft != nil || req.Columns != nil || req.Management != nil {
		var visible []string
		_ = json.Unmarshal([]byte(row.Columns), &visible)
		row.FixedLeft = resolveManagedFixedLeft(req.FixedLeft, req.Management, row.FixedLeft, visible)
	}

	if req.PageSize != nil {
		row.PageSize = normalizeViewPageSize(*req.PageSize)
	}

	row.UpdatedAt = time.Now().UTC()

	var members []*model.QueryViewMembers
	// 触发成员重建的时机：
	// 1) 显式修改了 read/write 成员；
	// 2) scope 发生切换（personal <-> space）；
	// 3) visibility 发生变化（例如 custom <-> all）。
	// 设计目标：成员配置作为"可复用草稿"保留，避免 scope 切换时被动丢失。
	needLoadExistingMembers := (req.Management != nil && req.Management.ReadBusinessIDs != nil) || membersChanged || !strings.EqualFold(originScope, row.Scope) || visibilityChanged || !strings.EqualFold(originVisibility, row.Visibility)
	if needLoadExistingMembers {
		existingMembers, err := l.loadMembersByViewID(row.Id)
		if err != nil {
			return nil, err
		}
		existingReadUserIDs, existingWriteUserIDs, existingReadGroupIDs, existingWriteGroupIDs := splitMemberIDsByPermission(existingMembers)
		targetReadUserIDs := existingReadUserIDs
		targetWriteUserIDs := existingWriteUserIDs
		targetReadGroupIDs := existingReadGroupIDs
		targetWriteGroupIDs := existingWriteGroupIDs
		if req.ReadUserIDs != nil {
			targetReadUserIDs = *req.ReadUserIDs
		}
		if req.WriteUserIDs != nil {
			targetWriteUserIDs = *req.WriteUserIDs
		}
		if req.ReadGroupIds != nil {
			targetReadGroupIDs = *req.ReadGroupIds
		}
		if req.WriteGroupIds != nil {
			targetWriteGroupIDs = *req.WriteGroupIds
		}
		// 仅在 scope=space 且 visibility=custom 时，要求至少存在一个 read 成员；
		// personal 视图和 visibility=all 不强制该约束（成员可作为后续切回 space 的预设）。
		if row.Scope == "space" && strings.EqualFold(row.Visibility, "custom") && !hasSpecifiedReadMembers(targetReadUserIDs, targetReadGroupIDs, targetWriteUserIDs, targetWriteGroupIDs) {
			hasBusiness, err := l.hasBusinessReadMembers(row.Id, req.Management)
			if err != nil {
				return nil, err
			}
			if !hasBusiness {
				return nil, fmt.Errorf(errCustomVisibilityMembersRequired)
			}
		}
		members = l.buildQueryViewMembers(row.Id, currentUserID, row.UpdatedAt, targetReadUserIDs, targetWriteUserIDs, targetReadGroupIDs, targetWriteGroupIDs)
	}

	if req.Management != nil {
		if err := l.patchManagedAtomically(row, members, req, membersChanged || !strings.EqualFold(originScope, row.Scope)); err != nil {
			return nil, err
		}
	} else if membersChanged || !strings.EqualFold(originScope, row.Scope) {
		if err := l.svcCtx.QueryViewModel.UpdateWithMembers(l.ctx, row, members); err != nil {
			return nil, err
		}
	} else {
		if _, err := l.svcCtx.QueryViewModel.Update(l.ctx, row); err != nil {
			return nil, err
		}
	}

	latestMembers, err := l.loadMembersByViewID(row.Id)
	if err != nil {
		return nil, err
	}

	dto, err := l.toQueryViewEntity(row, latestMembers, currentUserID)
	if err != nil {
		return nil, err
	}
	return &dto, nil
}

func (l *QueryViewLogic) Delete(id string) error {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return fmt.Errorf("query view model not configured")
	}
	currentUserID, _, err := l.resolveCurrentUser()
	if err != nil {
		return err
	}

	row, err := l.svcCtx.QueryViewModel.FindOne(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	members, e := l.loadMembersByViewID(row.Id)
	if e != nil {
		return e
	}
	_, p, e := l.managedPermissions(row, members)
	if e != nil {
		return e
	}
	if p != nil {
		if !p.CanDelete {
			return ErrPermUserGroupSpace
		}
	} else if err := l.ensureWritable(row, currentUserID); err != nil {
		return err
	}

	ret, err := l.svcCtx.QueryViewModel.SoftDelete(l.ctx, row.Id, time.Now().UTC())
	if err != nil {
		return err
	}
	affected, _ := ret.RowsAffected()
	if affected == 0 {
		return model.ErrNotFound
	}
	// 主视图软删时级联软删快捷筛选，避免僵尸数据。
	if l.svcCtx.QueryViewQuickFilterModel != nil {
		if _, err := l.svcCtx.QueryViewQuickFilterModel.SoftDeleteByViewID(l.ctx, row.Id, time.Now().UTC()); err != nil {
			return fmt.Errorf("cascade soft delete quick filters: %w", err)
		}
	}
	return nil
}

func validateCreateQueryViewRequest(req *CreateQueryViewRequest) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Entity = strings.TrimSpace(req.Entity)
	req.Scope = strings.TrimSpace(req.Scope)
	req.Visibility = strings.ToLower(strings.TrimSpace(req.Visibility))
	req.SpaceID = strings.TrimSpace(req.SpaceID)

	if req.Name == "" {
		return fmt.Errorf("name is required")
	}
	if req.Entity == "" {
		return fmt.Errorf("entity is required")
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

func mergeMemberPermissions(readUserIDs []string, writeUserIDs []string) map[string]string {
	permissions := make(map[string]string)
	for _, rawID := range readUserIDs {
		userID := strings.TrimSpace(rawID)
		if userID == "" {
			continue
		}
		permissions[userID] = "read"
	}
	for _, rawID := range writeUserIDs {
		userID := strings.TrimSpace(rawID)
		if userID == "" {
			continue
		}
		// write 覆盖 read：同一用户出现冲突时提升到 write。
		permissions[userID] = "write"
	}
	return permissions
}

// Write members can also read; every write entry uses the same nonblank grant rule.
func hasSpecifiedReadMembers(readUserIDs []string, readGroupIDs []string, additionalIDs ...[]string) bool {
	for _, ids := range append([][]string{readUserIDs, readGroupIDs}, additionalIDs...) {
		for _, id := range ids {
			if strings.TrimSpace(id) != "" {
				return true
			}
		}
	}
	return false
}

func splitMemberIDsByPermission(members []*model.QueryViewMembers) (readUserIDs, writeUserIDs, readGroupIDs, writeGroupIDs []string) {
	readUserIDs = make([]string, 0)
	writeUserIDs = make([]string, 0)
	readGroupIDs = make([]string, 0)
	writeGroupIDs = make([]string, 0)
	seenReadUser := make(map[string]struct{})
	seenWriteUser := make(map[string]struct{})
	seenReadGroup := make(map[string]struct{})
	seenWriteGroup := make(map[string]struct{})
	for _, member := range members {
		if member == nil {
			continue
		}
		permission := strings.ToLower(strings.TrimSpace(member.Permission))
		userID := ""
		if member.UserId.Valid {
			userID = strings.TrimSpace(member.UserId.String)
		}
		groupID := ""
		if member.GroupId.Valid {
			groupID = strings.TrimSpace(member.GroupId.String)
		}
		if userID != "" {
			if permission == "write" {
				if _, ok := seenWriteUser[userID]; !ok {
					seenWriteUser[userID] = struct{}{}
					writeUserIDs = append(writeUserIDs, userID)
				}
			} else {
				if _, ok := seenReadUser[userID]; !ok {
					seenReadUser[userID] = struct{}{}
					readUserIDs = append(readUserIDs, userID)
				}
			}
		}
		if groupID != "" {
			if permission == "write" {
				if _, ok := seenWriteGroup[groupID]; !ok {
					seenWriteGroup[groupID] = struct{}{}
					writeGroupIDs = append(writeGroupIDs, groupID)
				}
			} else {
				if _, ok := seenReadGroup[groupID]; !ok {
					seenReadGroup[groupID] = struct{}{}
					readGroupIDs = append(readGroupIDs, groupID)
				}
			}
		}
	}
	sort.Strings(readUserIDs)
	sort.Strings(writeUserIDs)
	sort.Strings(readGroupIDs)
	sort.Strings(writeGroupIDs)
	return
}

func (l *QueryViewLogic) buildQueryViewMembers(viewID, createdBy string, createdAt time.Time, readUserIDs, writeUserIDs, readGroupIDs, writeGroupIDs []string) []*model.QueryViewMembers {
	memberPermissionMap := mergeMemberPermissions(readUserIDs, writeUserIDs)
	groupPermissionMap := mergeGroupPermissions(readGroupIDs, writeGroupIDs)
	if len(memberPermissionMap) == 0 && len(groupPermissionMap) == 0 {
		return []*model.QueryViewMembers{}
	}

	members := make([]*model.QueryViewMembers, 0, len(memberPermissionMap)+len(groupPermissionMap))

	userIDs := make([]string, 0, len(memberPermissionMap))
	for userID := range memberPermissionMap {
		userIDs = append(userIDs, userID)
	}
	sort.Strings(userIDs)
	for _, userID := range userIDs {
		members = append(members, &model.QueryViewMembers{
			Id:         uuid.NewString(),
			ViewId:     strings.TrimSpace(viewID),
			UserId:     sql.NullString{String: userID, Valid: true},
			Permission: memberPermissionMap[userID],
			CreatedAt:  createdAt,
			CreatedBy:  strings.TrimSpace(createdBy),
			UpdatedBy:  sql.NullString{},
			DeletedAt:  sql.NullTime{},
		})
	}

	groupIDs := make([]string, 0, len(groupPermissionMap))
	for groupID := range groupPermissionMap {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Strings(groupIDs)
	for _, groupID := range groupIDs {
		members = append(members, &model.QueryViewMembers{
			Id:         uuid.NewString(),
			ViewId:     strings.TrimSpace(viewID),
			GroupId:    sql.NullString{String: groupID, Valid: true},
			Permission: groupPermissionMap[groupID],
			CreatedAt:  createdAt,
			CreatedBy:  strings.TrimSpace(createdBy),
			UpdatedBy:  sql.NullString{},
			DeletedAt:  sql.NullTime{},
		})
	}
	return members
}

func mergeGroupPermissions(readGroupIDs, writeGroupIDs []string) map[string]string {
	permissions := make(map[string]string)
	for _, rawID := range readGroupIDs {
		groupID := strings.TrimSpace(rawID)
		if groupID == "" {
			continue
		}
		permissions[groupID] = "read"
	}
	for _, rawID := range writeGroupIDs {
		groupID := strings.TrimSpace(rawID)
		if groupID == "" {
			continue
		}
		permissions[groupID] = "write"
	}
	return permissions
}

func normalizeJSONRaw(raw json.RawMessage, fallback string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fallback, nil
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return "", err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func normalizeJSONValue(value any, fallback string) (string, error) {
	if value == nil {
		return fallback, nil
	}
	out, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fallback, nil
	}
	return string(trimmed), nil
}

func ensureQueryViewListSpace(req *ListQueryViewsRequest) error {
	if req == nil {
		return nil
	}
	switch strings.TrimSpace(req.Entity) {
	case "requirement", "schedule", "bug":
		if strings.TrimSpace(req.SpaceID) == "" {
			return fmt.Errorf("spaceId is required")
		}
	}
	return nil
}

func (l *QueryViewLogic) validateSpaceAccess(spaceID string) error {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil
	}
	if l.svcCtx != nil && l.svcCtx.Conf().Auth.DisableMiddleware {
		return nil
	}

	// 系统管理员/空间管理员不受 authorized_space_ids 限制。
	if IsAdminFromCtx(l.ctx) {
		return nil
	}

	scope, ok := ctxkey.GetListScope(l.ctx)
	if !ok || len(scope.SpaceIDs) == 0 {
		return ErrPermUserGroupSpace
	}
	for _, authorizedSpaceID := range scope.SpaceIDs {
		if strings.TrimSpace(authorizedSpaceID) == spaceID {
			return nil
		}
	}
	return ErrPermUserGroupSpace
}

func (l *QueryViewLogic) validateSpaceIDsAccess(spaceIDs []string) error {
	if l.svcCtx != nil && l.svcCtx.Conf().Auth.DisableMiddleware {
		return nil
	}
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	scope, ok := ctxkey.GetListScope(l.ctx)
	if !ok || len(scope.SpaceIDs) == 0 {
		return ErrPermUserGroupSpace
	}
	authorizedSet := make(map[string]struct{}, len(scope.SpaceIDs))
	for _, id := range scope.SpaceIDs {
		authorizedSet[strings.TrimSpace(id)] = struct{}{}
	}
	for _, sid := range spaceIDs {
		if strings.TrimSpace(sid) == "" {
			continue
		}
		if _, ok := authorizedSet[strings.TrimSpace(sid)]; !ok {
			return ErrPermUserGroupSpace
		}
	}
	return nil
}

func (l *QueryViewLogic) validateSpaceExists(spaceID string) error {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return fmt.Errorf("space repository not configured")
	}
	_, err := l.svcCtx.SpaceRepo.Get(l.ctx, spaceID)
	if err == nil {
		return nil
	}
	if errors.Is(err, repo.ErrSpaceNotFound) {
		return fmt.Errorf("space not found")
	}
	return err
}

func (l *QueryViewLogic) resolveCurrentUser() (string, bool, error) {
	currentUserID, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
	if err != nil {
		return "", false, err
	}
	return currentUserID, IsAdminFromCtx(l.ctx), nil
}

func (l *QueryViewLogic) ensureReadable(row *model.QueryView, currentUserID string) error {
	if row == nil {
		return model.ErrNotFound
	}

	// 系统管理员保留空间视图治理权限，个人视图按创建者及显式成员授权。
	if IsSystemAdminFromCtx(l.ctx) && row.Scope != "personal" {
		return nil
	}
	if l.svcCtx.DefaultDB != nil {
		members, e := l.loadMembersByViewID(row.Id)
		if e != nil {
			return e
		}
		_, p, e := l.managedPermissions(row, members)
		if e != nil {
			return e
		}
		if p != nil && p.CanEdit {
			return nil
		}
	}
	currentUserID = strings.TrimSpace(currentUserID)
	if strings.TrimSpace(row.CreatedBy) == currentUserID {
		if strings.EqualFold(strings.TrimSpace(row.Scope), "space") && row.SpaceId.Valid {
			return l.validateSpaceAccess(row.SpaceId.String)
		}
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(row.Scope), "space") && !strings.EqualFold(strings.TrimSpace(row.Scope), "personal") {
		return ErrPermUserGroupSpace
	}
	if err := l.validateViewVisibleSpace(row); err != nil {
		return err
	}
	// scope=space 且 visibility=all 时，空间内成员默认可读（无需出现在 members 中）。
	if strings.EqualFold(strings.TrimSpace(row.Scope), "space") && strings.EqualFold(strings.TrimSpace(row.Visibility), "all") {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.QueryViewMembersModel == nil {
		return ErrPermUserGroupSpace
	}
	if l.svcCtx.DefaultDB != nil {
		settings, err := l.listSettings(row.Id)
		if err != nil {
			return err
		}
		if len(settings.ReadBusinessIDs) > 0 {
			ids, err := l.managementStore().ReadableBusinessViewIDs(l.ctx, currentUserID, row.Id)
			if err != nil {
				return err
			}
			if len(ids) > 0 {
				return nil
			}
		}
	}
	if allowed, err := l.hasViewGroupReadAccess(row.Id, currentUserID); err != nil {
		return err
	} else if allowed {
		return nil
	}
	member, err := l.svcCtx.QueryViewMembersModel.FindOneByViewIDAndUserID(l.ctx, row.Id, currentUserID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return ErrPermUserGroupSpace
		}
		return err
	}
	perm := strings.ToLower(strings.TrimSpace(member.Permission))
	// 查询可读权限判定：read / write 都视为"可读"。
	// 即 write 在权限语义上包含 read（write ⊇ read）。
	if perm != "read" && perm != "write" {
		return ErrPermUserGroupSpace
	}
	return nil
}

func (l *QueryViewLogic) ensureWritable(row *model.QueryView, currentUserID string) error {
	if row == nil {
		return model.ErrNotFound
	}

	// 系统管理员保留空间视图治理权限；空间管理员统一走视图 owner/write 校验。
	if IsSystemAdminFromCtx(l.ctx) && row.Scope != "personal" {
		return nil
	}
	if l.svcCtx.DefaultDB != nil {
		members, e := l.loadMembersByViewID(row.Id)
		if e != nil {
			return e
		}
		_, p, e := l.managedPermissions(row, members)
		if e != nil {
			return e
		}
		if p != nil {
			if p.CanEdit {
				return nil
			}
			return ErrPermUserGroupSpace
		}
	}
	currentUserID = strings.TrimSpace(currentUserID)
	if strings.TrimSpace(row.CreatedBy) == currentUserID {
		if strings.EqualFold(strings.TrimSpace(row.Scope), "space") && row.SpaceId.Valid {
			return l.validateSpaceAccess(row.SpaceId.String)
		}
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(row.Scope), "space") && !strings.EqualFold(strings.TrimSpace(row.Scope), "personal") {
		return ErrPermUserGroupSpace
	}
	if row.SpaceId.Valid {
		if err := l.validateSpaceAccess(row.SpaceId.String); err != nil {
			return err
		}
	}
	if l.svcCtx == nil || l.svcCtx.QueryViewMembersModel == nil {
		return ErrPermUserGroupSpace
	}
	member, err := l.svcCtx.QueryViewMembersModel.FindOneByViewIDAndUserID(l.ctx, row.Id, currentUserID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return ErrPermUserGroupSpace
		}
		return err
	}
	if strings.ToLower(strings.TrimSpace(member.Permission)) != "write" {
		return ErrPermUserGroupSpace
	}
	return nil
}

func (l *QueryViewLogic) resolveReadableViewIDs(currentUserID string) ([]string, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewMembersModel == nil {
		return []string{}, nil
	}

	// 1) 查当前用户所属群组 ID（user_group_members 表）。
	var groupIDs []string
	if l.svcCtx.DefaultDB != nil {
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("user_group_members").
			Select("user_group_id").
			Where("user_id = ? AND deleted_at IS NULL", strings.TrimSpace(currentUserID)).
			Pluck("user_group_id", &groupIDs).Error
		if err != nil {
			logx.Errorf("resolveReadableViewIDs: query user groups failed: %v", err)
		}
	}

	// 2) 查 query_view_members：user_id = ? OR group_id IN (?)。
	rows, err := l.svcCtx.QueryViewMembersModel.FindByUserOrGroup(l.ctx, strings.TrimSpace(currentUserID), groupIDs)
	if err != nil {
		return nil, err
	}
	viewIDSet := make(map[string]struct{})
	for _, row := range rows {
		if row == nil {
			continue
		}
		perm := strings.ToLower(strings.TrimSpace(row.Permission))
		// 列表收敛规则与 ensureReadable 一致：read / write 均纳入可读视图集合。
		if perm != "read" && perm != "write" {
			continue
		}
		viewID := strings.TrimSpace(row.ViewId)
		if viewID == "" {
			continue
		}
		viewIDSet[viewID] = struct{}{}
	}
	if l.svcCtx.DefaultDB != nil {
		ids, err := l.managementStore().ReadableBusinessViewIDs(l.ctx, currentUserID, "")
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			viewIDSet[id] = struct{}{}
		}
	}
	viewIDs := make([]string, 0, len(viewIDSet))
	for viewID := range viewIDSet {
		viewIDs = append(viewIDs, viewID)
	}
	sort.Strings(viewIDs)
	return viewIDs, nil
}

func (l *QueryViewLogic) toQueryViewEntity(row *model.QueryView, members []*model.QueryViewMembers, currentUserID string) (QueryViewEntity, error) {
	// 读路径：响应补全 dicts；PersistOnRead=true 时通过 persistQueryViewFilter 回写旧数据。
	filter, err := l.ensureQueryViewFilterDicts(row)
	if err != nil {
		return QueryViewEntity{}, err
	}
	filter, err = normalizeJSONRaw(json.RawMessage(requirementstatus.FilterForEntity(row.Entity, filter)), "{}")
	if err != nil {
		return QueryViewEntity{}, err
	}
	groupBy, err := normalizeJSONRaw(json.RawMessage(row.GroupBy), "[]")
	if err != nil {
		return QueryViewEntity{}, err
	}
	sort, err := normalizeJSONRaw(json.RawMessage(row.Sort), "[]")
	if err != nil {
		return QueryViewEntity{}, err
	}
	columnsRaw, err := normalizeJSONRaw(json.RawMessage(row.Columns), "[]")
	if err != nil {
		return QueryViewEntity{}, err
	}
	columns := make([]string, 0)
	_ = json.Unmarshal([]byte(columnsRaw), &columns)
	readUsers, writeUsers, readGroups, writeGroups := l.resolveMemberOwners(members)
	visibility := strings.TrimSpace(row.Visibility)
	if visibility == "" {
		visibility = "custom"
	}

	dto := QueryViewEntity{
		ID:          row.Id,
		Name:        row.Name,
		Entity:      row.Entity,
		Scope:       row.Scope,
		Visibility:  visibility,
		EnableWrite: l.canWriteView(row, members, currentUserID),
		Creator:     l.resolveViewCreator(row.CreatedBy),
		Filter:      json.RawMessage(filter),
		GroupBy:     json.RawMessage(groupBy),
		Sort:        json.RawMessage(sort),
		Columns:     columns,
		FixedLeft:   decodeViewFixedLeft(row.FixedLeft),
		PageSize:    normalizeViewPageSize(row.PageSize),
		ReadUsers:   readUsers,
		WriteUsers:  writeUsers,
		ReadGroups:  readGroups,
		WriteGroups: writeGroups,
		CreatedBy:   row.CreatedBy,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
	if row.SpaceId.Valid {
		dto.SpaceID = strings.TrimSpace(row.SpaceId.String)
	}
	// 加载 view_spaces 关联的空间列表
	if l.svcCtx.ViewSpacesModel != nil {
		dto.SpaceIDs, _ = l.svcCtx.ViewSpacesModel.FindByViewID(l.ctx, row.Id)
	}
	if len(dto.SpaceIDs) == 0 && dto.SpaceID != "" {
		dto.SpaceIDs = []string{dto.SpaceID}
	}
	if err := l.enrichManagement(&dto, row, members); err != nil {
		return dto, err
	}
	dto.FilterData = l.resolveFilterData(json.RawMessage(filter))
	return dto, nil
}

// filterPayload 解析 filter JSON 中的 scopePersonIds / scopeGroupIds。
type filterPayload struct {
	ScopePersonIDs []string `json:"scopePersonIds"`
	ScopeGroupIDs  []string `json:"scopeGroupIds"`
}

func (l *QueryViewLogic) resolveFilterData(filter json.RawMessage) *QueryViewFilterData {
	var fp filterPayload
	if err := json.Unmarshal(filter, &fp); err != nil {
		return nil
	}
	if len(fp.ScopePersonIDs) == 0 && len(fp.ScopeGroupIDs) == 0 {
		return nil
	}

	fd := &QueryViewFilterData{}

	// 展开人员
	if len(fp.ScopePersonIDs) > 0 {
		users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, fp.ScopePersonIDs)
		if err == nil {
			for _, u := range users {
				if u == nil {
					continue
				}
				fd.ScopePerson = append(fd.ScopePerson, types.LifecycleProjectOwner{
					ID:         u.Id,
					UserKey:    u.UserKey,
					Username:   u.Username,
					AvatarURL:  nullableStringOrEmpty(u.AvatarURL),
					Department: nullableStringOrEmpty(u.Department),
				})
			}
		}
	}

	// 展开群组
	if len(fp.ScopeGroupIDs) > 0 {
		type groupRow struct {
			ID          string `gorm:"column:id"`
			Name        string `gorm:"column:name"`
			MemberCount int    `gorm:"column:member_count"`
		}
		var groups []groupRow
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("user_groups ug").
			Select("ug.id, ug.name, COALESCE((SELECT COUNT(*) FROM user_group_members ugm WHERE ugm.user_group_id = ug.id AND ugm.deleted_at IS NULL), 0) AS member_count").
			Where("ug.id IN ? AND ug.deleted_at IS NULL", fp.ScopeGroupIDs).
			Find(&groups).Error; err == nil {
			for _, g := range groups {
				fd.ScopeGroup = append(fd.ScopeGroup, QueryViewGroupInfo{
					ID:          g.ID,
					Name:        g.Name,
					MemberCount: g.MemberCount,
				})
			}
		}
	}

	if len(fd.ScopePerson) == 0 && len(fd.ScopeGroup) == 0 {
		return nil
	}
	return fd
}

func (l *QueryViewLogic) canWriteView(row *model.QueryView, members []*model.QueryViewMembers, currentUserID string) bool {
	if row == nil {
		return false
	}

	// 系统管理员保留空间视图治理权限。
	if IsSystemAdminFromCtx(l.ctx) && row.Scope != "personal" {
		return true
	}
	currentUserID = strings.TrimSpace(currentUserID)
	if currentUserID == "" {
		return false
	}
	if strings.TrimSpace(row.CreatedBy) == currentUserID {
		if strings.EqualFold(strings.TrimSpace(row.Scope), "space") && row.SpaceId.Valid {
			return l.validateSpaceAccess(row.SpaceId.String) == nil
		}
		return true
	}
	if !strings.EqualFold(strings.TrimSpace(row.Scope), "space") && !strings.EqualFold(strings.TrimSpace(row.Scope), "personal") {
		return false
	}
	if row.SpaceId.Valid && l.validateSpaceAccess(row.SpaceId.String) != nil {
		return false
	}
	for _, member := range members {
		if member == nil {
			continue
		}
		userID := ""
		if member.UserId.Valid {
			userID = strings.TrimSpace(member.UserId.String)
		}
		if userID != currentUserID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(member.Permission), "write") {
			return true
		}
	}
	// 检查当前用户是否属于任何 write 群组
	writeGroupIDs := l.resolveWriteGroupIDs(members)
	if len(writeGroupIDs) > 0 {
		userGroupIDs := l.getUserGroupIDs(currentUserID)
		for _, ugID := range userGroupIDs {
			for _, wgID := range writeGroupIDs {
				if ugID == wgID {
					return true
				}
			}
		}
	}
	return false
}

// resolveWriteGroupIDs 从 members 中提取所有 write 权限的群组 ID。
func (l *QueryViewLogic) resolveWriteGroupIDs(members []*model.QueryViewMembers) []string {
	var ids []string
	for _, m := range members {
		if m == nil || !m.GroupId.Valid {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(m.Permission), "write") {
			ids = append(ids, strings.TrimSpace(m.GroupId.String))
		}
	}
	return ids
}

// getUserGroupIDs 查询当前用户所属的用户组 ID 列表。
func (l *QueryViewLogic) getUserGroupIDs(userID string) []string {
	if l.svcCtx == nil || l.svcCtx.UserGroupMembersModel == nil {
		return nil
	}
	ids, err := l.svcCtx.UserGroupMembersModel.FindUserGroupIDs(l.ctx, strings.TrimSpace(userID))
	if err != nil {
		return nil
	}
	return ids
}

func (l *QueryViewLogic) loadMembersByViewID(viewID string) ([]*model.QueryViewMembers, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewMembersModel == nil {
		return []*model.QueryViewMembers{}, nil
	}
	return l.svcCtx.QueryViewMembersModel.FindByViewID(l.ctx, strings.TrimSpace(viewID))
}

func (l *QueryViewLogic) queryViewMembersByViewID(viewIDs []string) (map[string][]*model.QueryViewMembers, error) {
	result := make(map[string][]*model.QueryViewMembers)
	if len(viewIDs) == 0 || l.svcCtx == nil || l.svcCtx.QueryViewMembersModel == nil {
		return result, nil
	}
	rows, err := l.svcCtx.QueryViewMembersModel.FindByViewIDs(l.ctx, viewIDs)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		result[row.ViewId] = append(result[row.ViewId], row)
	}
	return result, nil
}

func (l *QueryViewLogic) resolveMemberOwners(members []*model.QueryViewMembers) ([]types.LifecycleProjectOwner, []types.LifecycleProjectOwner, []QueryViewGroupInfo, []QueryViewGroupInfo) {
	if len(members) == 0 {
		return []types.LifecycleProjectOwner{}, []types.LifecycleProjectOwner{}, nil, nil
	}
	lifecycleLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)

	// 并发解析成员用户信息，避免在循环内串行 IO 放大延迟。
	const maxConcurrent = 8
	ownerByUserID := make(map[string]*types.LifecycleProjectOwner)
	uniqueUserIDs := make([]string, 0, len(members))
	seenUserIDs := make(map[string]struct{})
	for _, member := range members {
		if member == nil {
			continue
		}
		if !member.UserId.Valid {
			continue
		}
		userID := strings.TrimSpace(member.UserId.String)
		if userID == "" {
			continue
		}
		if _, ok := seenUserIDs[userID]; ok {
			continue
		}
		seenUserIDs[userID] = struct{}{}
		uniqueUserIDs = append(uniqueUserIDs, userID)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, maxConcurrent)
	for _, uid := range uniqueUserIDs {
		userID := uid
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			owner := lifecycleLogic.resolveProjectOwner(userID)
			if owner == nil {
				return
			}
			mu.Lock()
			ownerByUserID[userID] = owner
			mu.Unlock()
		}()
	}
	wg.Wait()

	readUsers := make([]types.LifecycleProjectOwner, 0)
	writeUsers := make([]types.LifecycleProjectOwner, 0)
	seenRead := make(map[string]struct{})
	seenWrite := make(map[string]struct{})

	// 群组解析
	readGroups := make([]QueryViewGroupInfo, 0)
	writeGroups := make([]QueryViewGroupInfo, 0)
	seenReadGroup := make(map[string]struct{})
	seenWriteGroup := make(map[string]struct{})

	for _, member := range members {
		if member == nil {
			continue
		}
		// 用户维度
		userID := ""
		if member.UserId.Valid {
			userID = strings.TrimSpace(member.UserId.String)
		}
		if userID != "" {
			owner, ok := ownerByUserID[userID]
			if ok && owner != nil {
				if member.Permission == "write" {
					if _, ok := seenWrite[owner.ID]; ok {
						continue
					}
					seenWrite[owner.ID] = struct{}{}
					writeUsers = append(writeUsers, *owner)
					continue
				}
				if _, ok := seenRead[owner.ID]; ok {
					continue
				}
				seenRead[owner.ID] = struct{}{}
				readUsers = append(readUsers, *owner)
			}
		}
		// 群组维度
		if member.GroupId.Valid {
			groupID := strings.TrimSpace(member.GroupId.String)
			if groupID == "" {
				continue
			}
			info := QueryViewGroupInfo{ID: groupID}
			if member.Permission == "write" {
				if _, ok := seenWriteGroup[groupID]; ok {
					continue
				}
				seenWriteGroup[groupID] = struct{}{}
				writeGroups = append(writeGroups, info)
			} else {
				if _, ok := seenReadGroup[groupID]; ok {
					continue
				}
				seenReadGroup[groupID] = struct{}{}
				readGroups = append(readGroups, info)
			}
		}
	}
	sort.SliceStable(readUsers, func(i, j int) bool { return readUsers[i].ID < readUsers[j].ID })
	sort.SliceStable(writeUsers, func(i, j int) bool { return writeUsers[i].ID < writeUsers[j].ID })

	// 填充群组名称
	l.fillGroupNames(readGroups)
	l.fillGroupNames(writeGroups)

	return readUsers, writeUsers, readGroups, writeGroups
}

// fillGroupNames 通过 GORM 批量查询群组名称并回填到 info 切片。
func (l *QueryViewLogic) fillGroupNames(groups []QueryViewGroupInfo) {
	if len(groups) == 0 || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return
	}
	ids := make([]string, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	type nameRow struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	var rows []nameRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("user_groups").
		Select("id, name").
		Where("id IN ? AND deleted_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return
	}
	nameMap := make(map[string]string, len(rows))
	for _, r := range rows {
		nameMap[r.ID] = r.Name
	}
	for i := range groups {
		if n, ok := nameMap[groups[i].ID]; ok {
			groups[i].Name = n
		}
	}
}

func (l *QueryViewLogic) resolveViewCreator(createdBy string) types.LifecycleProjectOwner {
	creator := NewLifecycleAPILogic(l.ctx, l.svcCtx).resolveProjectOwner(createdBy)
	if creator == nil {
		return types.LifecycleProjectOwner{}
	}
	return *creator
}

// normalizeViewPageSize 将视图持久化的每页条数归一到 [1,100]，默认 20。
func normalizeViewPageSize(pageSize int) int {
	if pageSize <= 0 {
		return 20
	}
	if pageSize > 100 {
		return 100
	}
	return pageSize
}

func IsQueryViewNotFound(err error) bool {
	return errors.Is(err, model.ErrNotFound)
}

// --- 批量预解析辅助方法 ---

// resolveProjectOwnersBatch 批量查询用户信息，返回 userID → Owner 映射。
func (l *QueryViewLogic) resolveProjectOwnersBatch(userIDs []string) map[string]*types.LifecycleProjectOwner {
	result := make(map[string]*types.LifecycleProjectOwner, len(userIDs))
	if len(userIDs) == 0 || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return result
	}
	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, userIDs)
	if err != nil {
		logx.Errorf("resolveProjectOwnersBatch: %v", err)
		return result
	}
	for _, u := range users {
		if u == nil {
			continue
		}
		avatarURL := ""
		if u.AvatarURL.Valid {
			avatarURL = strings.TrimSpace(u.AvatarURL.String)
		}
		result[u.Id] = &types.LifecycleProjectOwner{
			ID:         u.Id,
			UserKey:    u.UserKey,
			Username:   u.Username,
			AvatarURL:  avatarURL,
			Department: nullableStringOrEmpty(u.Department),
		}
	}
	return result
}

// collectAllUniqueUserIDs 从 memberMap 中提取所有不重复的 userId。
func (l *QueryViewLogic) collectAllUniqueUserIDs(memberMap map[string][]*model.QueryViewMembers) []string {
	seen := make(map[string]struct{})
	var ids []string
	for _, members := range memberMap {
		for _, m := range members {
			if m == nil || !m.UserId.Valid {
				continue
			}
			uid := strings.TrimSpace(m.UserId.String)
			if uid == "" {
				continue
			}
			if _, ok := seen[uid]; ok {
				continue
			}
			seen[uid] = struct{}{}
			ids = append(ids, uid)
		}
	}
	return ids
}

// toQueryViewEntityWithPreResolved 使用预查好的数据做 DTO 转换，避免 N+1 查询。
// 当 vm 为 nil 或 resolved 为空时，退化到原始 toQueryViewEntity 行为。
func (l *QueryViewLogic) toQueryViewEntityWithPreResolved(
	row *model.QueryView,
	members []*model.QueryViewMembers,
	currentUserID string,
	vm map[filterDictResolveKind]map[string]struct{},
	resolved map[filterDictResolveKind]map[string]string,
	creatorMap map[string]*types.LifecycleProjectOwner,
	userOwnerMap map[string]*types.LifecycleProjectOwner,
) (QueryViewEntity, error) {
	// Filter 补全：有预解析数据时用预解析，否则退化到原始逻辑。
	var filter string
	var err error
	if len(vm) > 0 && len(resolved) > 0 {
		filter, _ = applyFilterDictsFromResolved(row.Entity, row.Filter, vm, resolved)
	} else {
		filter, err = l.ensureQueryViewFilterDicts(row)
		if err != nil {
			return QueryViewEntity{}, err
		}
	}
	filter, err = normalizeJSONRaw(json.RawMessage(requirementstatus.FilterForEntity(row.Entity, filter)), "{}")
	if err != nil {
		return QueryViewEntity{}, err
	}
	groupBy, err := normalizeJSONRaw(json.RawMessage(row.GroupBy), "[]")
	if err != nil {
		return QueryViewEntity{}, err
	}
	sortVal, err := normalizeJSONRaw(json.RawMessage(row.Sort), "[]")
	if err != nil {
		return QueryViewEntity{}, err
	}
	columnsRaw, err := normalizeJSONRaw(json.RawMessage(row.Columns), "[]")
	if err != nil {
		return QueryViewEntity{}, err
	}
	columns := make([]string, 0)
	_ = json.Unmarshal([]byte(columnsRaw), &columns)

	// 成员解析：用预查好的 userOwnerMap 替代并发 goroutine。
	readUsers, writeUsers, readGroups, writeGroups := l.resolveMemberOwnersWithMap(members, userOwnerMap)

	visibility := strings.TrimSpace(row.Visibility)
	if visibility == "" {
		visibility = "custom"
	}

	// Creator：优先用预查 map。
	var creator types.LifecycleProjectOwner
	if c, ok := creatorMap[row.CreatedBy]; ok && c != nil {
		creator = *c
	} else {
		creator = l.resolveViewCreator(row.CreatedBy)
	}

	dto := QueryViewEntity{
		ID:          row.Id,
		Name:        row.Name,
		Entity:      row.Entity,
		Scope:       row.Scope,
		Visibility:  visibility,
		EnableWrite: l.canWriteView(row, members, currentUserID),
		Creator:     creator,
		Filter:      json.RawMessage(filter),
		GroupBy:     json.RawMessage(groupBy),
		Sort:        json.RawMessage(sortVal),
		Columns:     columns,
		FixedLeft:   decodeViewFixedLeft(row.FixedLeft),
		PageSize:    normalizeViewPageSize(row.PageSize),
		ReadUsers:   readUsers,
		WriteUsers:  writeUsers,
		ReadGroups:  readGroups,
		WriteGroups: writeGroups,
		CreatedBy:   row.CreatedBy,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
	if row.SpaceId.Valid {
		dto.SpaceID = strings.TrimSpace(row.SpaceId.String)
	}
	// 加载 view_spaces 关联的空间列表
	if l.svcCtx.ViewSpacesModel != nil {
		if l.listManagement != nil && l.listManagement.spaces != nil {
			dto.SpaceIDs = l.listManagement.spaces[row.Id]
		} else {
			dto.SpaceIDs, _ = l.svcCtx.ViewSpacesModel.FindByViewID(l.ctx, row.Id)
		}
	}
	if len(dto.SpaceIDs) == 0 && dto.SpaceID != "" {
		dto.SpaceIDs = []string{dto.SpaceID}
	}
	// 列表路径不展开 filterData（人员/群组详情）。
	if err := l.enrichManagement(&dto, row, members); err != nil {
		return dto, err
	}
	dto.FilterData = nil
	return dto, nil
}

// resolveMemberOwnersWithMap 使用预查好的 userOwnerMap 解析成员所有者。
func (l *QueryViewLogic) resolveMemberOwnersWithMap(
	members []*model.QueryViewMembers,
	userOwnerMap map[string]*types.LifecycleProjectOwner,
) ([]types.LifecycleProjectOwner, []types.LifecycleProjectOwner, []QueryViewGroupInfo, []QueryViewGroupInfo) {
	if len(members) == 0 {
		return []types.LifecycleProjectOwner{}, []types.LifecycleProjectOwner{}, nil, nil
	}

	readUsers := make([]types.LifecycleProjectOwner, 0)
	writeUsers := make([]types.LifecycleProjectOwner, 0)
	seenRead := make(map[string]struct{})
	seenWrite := make(map[string]struct{})

	readGroups := make([]QueryViewGroupInfo, 0)
	writeGroups := make([]QueryViewGroupInfo, 0)
	seenReadGroup := make(map[string]struct{})
	seenWriteGroup := make(map[string]struct{})

	for _, member := range members {
		if member == nil {
			continue
		}
		// 用户维度
		userID := ""
		if member.UserId.Valid {
			userID = strings.TrimSpace(member.UserId.String)
		}
		if userID != "" {
			owner := userOwnerMap[userID]
			if owner != nil {
				if member.Permission == "write" {
					if _, ok := seenWrite[owner.ID]; !ok {
						seenWrite[owner.ID] = struct{}{}
						writeUsers = append(writeUsers, *owner)
					}
				} else {
					if _, ok := seenRead[owner.ID]; !ok {
						seenRead[owner.ID] = struct{}{}
						readUsers = append(readUsers, *owner)
					}
				}
			}
		}
		// 群组维度
		if member.GroupId.Valid {
			groupID := strings.TrimSpace(member.GroupId.String)
			if groupID == "" {
				continue
			}
			info := QueryViewGroupInfo{ID: groupID}
			if member.Permission == "write" {
				if _, ok := seenWriteGroup[groupID]; !ok {
					seenWriteGroup[groupID] = struct{}{}
					writeGroups = append(writeGroups, info)
				}
			} else {
				if _, ok := seenReadGroup[groupID]; !ok {
					seenReadGroup[groupID] = struct{}{}
					readGroups = append(readGroups, info)
				}
			}
		}
	}
	sort.SliceStable(readUsers, func(i, j int) bool { return readUsers[i].ID < readUsers[j].ID })
	sort.SliceStable(writeUsers, func(i, j int) bool { return writeUsers[i].ID < writeUsers[j].ID })

	l.fillGroupNames(readGroups)
	l.fillGroupNames(writeGroups)

	return readUsers, writeUsers, readGroups, writeGroups
}

// A JSON null preserves legacy defaults; [] means explicitly unpinned.
func encodeViewFixedLeft(pins *[]string, columns []string) string {
	if pins == nil {
		return "null"
	}
	wanted := make(map[string]bool)
	for _, key := range *pins {
		wanted[key] = true
	}
	normalized := make([]string, 0)
	for _, key := range columns {
		if wanted[key] {
			normalized = append(normalized, key)
			delete(wanted, key)
		}
	}
	raw, _ := json.Marshal(normalized)
	return string(raw)
}

func decodeViewFixedLeft(raw string) *[]string {
	var pins []string
	if json.Unmarshal([]byte(raw), &pins) != nil || pins == nil {
		return nil
	}
	return &pins
}

// Keep both client contracts consistent. An explicit top-level value takes precedence;
// omitted values retain legacy defaults, while an empty list explicitly unpins all columns.
func resolveManagedFixedLeft(explicit *[]string, settings *queryviews.Settings, previous string, columns []string) string {
	pins := explicit
	if pins == nil && settings != nil && settings.FixedLeft != nil {
		pins = &settings.FixedLeft
	}
	if pins == nil {
		pins = decodeViewFixedLeft(previous)
	}
	raw := encodeViewFixedLeft(pins, columns)
	if settings != nil {
		if normalized := decodeViewFixedLeft(raw); normalized != nil {
			settings.FixedLeft = *normalized
		}
	}
	return raw
}
