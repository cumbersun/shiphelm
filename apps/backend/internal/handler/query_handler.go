/*
 * @file internal/handler/query_handler.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner black-fe, totoro-wbe
 */
package handler

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryfeedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	querymission "gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	queryrelated "gateai_aicp/apps/backend/internal/queryengine/sources/related"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	queryreqbug "gateai_aicp/apps/backend/internal/queryengine/sources/requirement_bug"
	queryworkitem "gateai_aicp/apps/backend/internal/queryengine/sources/workitem"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type querySchemaResponse struct {
	Entity      string                  `json:"entity"`
	FieldGroups []querySchemaFieldGroup `json:"fieldGroups"`
}

type querySchemaFieldGroup struct {
	DataType    fieldtype.FieldType `json:"dataType"`
	DisplayName string              `json:"displayName"`
	Description string              `json:"description"`
	Fields      []queryengine.Field `json:"fields"`
}

type queryOptionItem struct {
	Value       string `json:"value"`
	DisplayName string `json:"displayName"`
}

type queryOptionsResponse struct {
	Items   []queryOptionItem `json:"items"`
	HasMore bool              `json:"hasMore"`
}

type queryViewPath struct {
	ID string `path:"id"`
}

type queryViewQuickFilterCollectionPath struct {
	ViewID string `path:"viewId"`
}

type queryViewQuickFilterPath struct {
	ViewID string `path:"viewId"`
	ID     string `path:"id"`
}

var querySchemaGroupOrder = []fieldtype.FieldType{
	fieldtype.FieldText,
	fieldtype.FieldEnum,
	fieldtype.FieldUser,
	fieldtype.FieldMine,
	fieldtype.FieldDate,
	fieldtype.FieldTimestamptz,
	fieldtype.FieldRelation,
	fieldtype.FieldOther,
}

// 提前注册：
// 第二层 map 的 key 必须与 queryengine.Field.key 保持一致（对应 /api/query/options 的 fieldKey 参数）。
// 静态枚举 options 真源见 enums.StaticFieldOptions，供 /query/options 与 /query/groups 组头排序共用。

// GetQuerySchemaHandler 返回 Query Engine Schema 定义。
// GET /api/query/schema?entity=requirement
func GetQuerySchemaHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	_ = svcCtx
	return func(w http.ResponseWriter, r *http.Request) {
		entity := strings.TrimSpace(r.URL.Query().Get("entity"))
		if entity == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "entity is required")
			return
		}

		var resource queryengine.Resource
		switch entity {
		case "feedback":
			resource = queryfeedback.FeedbackResource
		case "requirement":
			resource = queryrequirement.RequirementResource
		case "bug":
			resource = querybug.BugResource
		case "requirement_bug":
			resource = queryreqbug.RequirementBugResource
		case "project":
			resource = queryproject.ProjectResource
		case "work_item":
			resource = queryworkitem.WorkItemResource
		case "mission":
			resource = querymission.MissionResource
		default:
			writeLifecycleError(r, w, http.StatusBadRequest, "unsupported entity")
			return
		}

		if entity == "requirement" && r.URL.Query().Get("viewGrouping") == "true" {
			resource = queryrequirement.ViewGroupingResource()
		}
		lifecyclehttp.WriteJSON(w, r, http.StatusOK, buildQuerySchemaResponse(resource))
	}
}

func buildQuerySchemaResponse(resource queryengine.Resource) querySchemaResponse {
	resource = queryrelated.WithFields(resource)
	groupMap := make(map[fieldtype.FieldType]*querySchemaFieldGroup)
	// 按 ProjectFields 原始顺序记录各组首次出现顺序。
	orderedGroups := make([]fieldtype.FieldType, 0, len(querySchemaGroupOrder))
	seenGroups := make(map[fieldtype.FieldType]struct{})

	for _, field := range resource.Fields {
		dt := field.DataType
		group, ok := groupMap[dt]
		if !ok {
			meta, hasMeta := fieldtype.FieldTypeCatalog[dt]
			if !hasMeta {
				meta = fieldtype.FieldTypeMeta{
					DataType:    dt,
					DisplayName: string(dt),
					Description: "",
				}
			}
			group = &querySchemaFieldGroup{
				DataType:    dt,
				DisplayName: meta.DisplayName,
				Description: meta.Description,
				Fields:      make([]queryengine.Field, 0),
			}
			groupMap[dt] = group
			if _, seen := seenGroups[dt]; !seen {
				seenGroups[dt] = struct{}{}
				orderedGroups = append(orderedGroups, dt)
			}
		}
		copyField := *field
		if writer, ok := fieldwriter.Lookup(resource.Entity, field.Key); ok {
			copyField.WriteCapability = &queryengine.FieldWriteCapability{Suggestible: true, Writable: true, UpdateKey: writer.UpdateKey, UpdateMode: "patch", Required: writer.Required}
		}
		if field.Key == "requirement_creator" || (field.Key == "created_by" && field.DataType == fieldtype.FieldUser) {
			copyField.Label = "创建人"
		}
		// Business selectors expose six choices; keep runtime capabilities intact
		// so existing saved collection predicates can still be queried unchanged.
		switch field.Key {
		case "lead_business", "primary_business", "initiator_business", "collaborator_business":
			copyField.Capability.Operators = nil
			for _, key := range []string{"in", "all_not_in", "equals", "not_equals", "is_empty", "is_not_empty"} {
				for _, op := range field.Capability.Operators {
					if string(op.Operator) == key {
						copyField.Capability.Operators = append(copyField.Capability.Operators, op)
						break
					}
				}
			}
		}
		// Hide editor-only dead ends without removing runtime compatibility.
		if field.Key == "id" {
			copyField.Capability.Filterable = false
		}
		hideOps := map[string]bool{}
		switch {
		case (resource.Entity == "requirement" || resource.Entity == "bug") && field.Key == "description":
			hideOps = map[string]bool{"equals": true, "not_equals": true}
		case resource.Entity == "project" && field.Key == "requirement_count":
			hideOps = map[string]bool{"is_empty": true, "is_not_empty": true}
		case resource.Entity == "project" && field.Key == "is_closed":
			hideOps = map[string]bool{"in": true, "all_not_in": true, "is_empty": true, "is_not_empty": true}
		case resource.Entity == "feedback" && field.Key == "current_assignees":
			hideOps = map[string]bool{"contains": true, "not_contains": true}
		}
		if len(hideOps) > 0 {
			copyField.Capability.Operators = nil
			for _, op := range field.Capability.Operators {
				if !hideOps[string(op.Operator)] {
					copyField.Capability.Operators = append(copyField.Capability.Operators, op)
				}
			}
		}
		if resource.Entity == "requirement" && field.Key == "current_visible_node" {
			copyField.ValueAliases = requirementstatus.Aliases()
			copyField.NormalizationVersion = requirementstatus.Version
		}
		group.Fields = append(group.Fields, copyField)
	}

	resp := querySchemaResponse{
		Entity:      resource.Entity,
		FieldGroups: make([]querySchemaFieldGroup, 0, len(orderedGroups)),
	}
	for _, dt := range orderedGroups {
		resp.FieldGroups = append(resp.FieldGroups, *groupMap[dt])
	}
	return resp
}

// GetQueryOptionsHandler 按字段返回候选值。
// GET /api/query/options?entity=requirement&fieldKey=priority
func GetQueryOptionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	_ = svcCtx
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		entity := strings.TrimSpace(q.Get("entity"))
		if entity == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "entity is required")
			return
		}

		fieldKey := strings.TrimSpace(q.Get("fieldKey"))
		if fieldKey == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "fieldKey is required")
			return
		}

		options, err := resolveQueryOptions(r.Context(), svcCtx, entity, fieldKey)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		lifecyclehttp.WriteJSON(w, r, http.StatusOK, queryOptionsResponse{
			Items:   options,
			HasMore: false,
		})
	}
}

func resolveQueryOptions(ctx context.Context, svcCtx *svc.ServiceContext, entity, fieldKey string) ([]queryOptionItem, error) {
	// 动态查询：当前可见节点状态文本选项
	if entity == "requirement" && fieldKey == "current_visible_node" {
		return resolveCurrentVisibleNodeOptions(ctx, svcCtx)
	}

	if entity == "requirement" && fieldKey == "workflow_template" {
		if svcCtx == nil || svcCtx.RequirementTemplateRepo == nil {
			return []queryOptionItem{}, nil
		}
		templates, err := svcCtx.RequirementTemplateRepo.List(ctx, "PUBLISHED", nil)
		if err != nil {
			return nil, err
		}
		options := make([]queryOptionItem, 0, len(templates))
		for _, tpl := range templates {
			options = append(options, queryOptionItem{Value: tpl.TemplateKey, DisplayName: tpl.Name})
		}
		return options, nil
	}
	if entity == "requirement" && fieldKey == "current_node" {
		if svcCtx == nil || svcCtx.DefaultDB == nil {
			return []queryOptionItem{}, nil
		}
		var titles []string
		err := svcCtx.DefaultDB.WithContext(ctx).Table("requirement_template_nodes").
			Distinct("title").Where("deleted_at IS NULL AND title <> ''").Order("title ASC").Pluck("title", &titles).Error
		if err != nil {
			return nil, err
		}
		options := make([]queryOptionItem, 0, len(titles))
		for _, title := range titles {
			options = append(options, queryOptionItem{Value: title, DisplayName: title})
		}
		return options, nil
	}
	options, ok := enums.GetStaticFieldOptions(entity, fieldKey)
	if !ok {
		if _, entityOK := enums.StaticFieldOptions[entity]; !entityOK {
			return nil, fmt.Errorf("unsupported entity")
		}
		return nil, fmt.Errorf("unsupported fieldKey")
	}
	return toQueryOptionItems(options), nil
}

func resolveCurrentVisibleNodeOptions(ctx context.Context, svcCtx *svc.ServiceContext) ([]queryOptionItem, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return []queryOptionItem{}, nil
	}
	type row struct {
		StatusText string `db:"status_text"`
	}
	var rows []row
	err := svcCtx.DefaultDB.WithContext(ctx).Table("requirement_template_nodes").
		Where("deleted_at IS NULL").
		Where("status_text IS NOT NULL AND status_text <> ''").
		Distinct("status_text").
		Order("status_text ASC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("query template status_text failed: %w", err)
	}
	items := make([]queryOptionItem, 0, len(rows)+len(enums.RequirementStatusOptions))
	seen := map[string]bool{}
	for _, r := range rows {
		r.StatusText = requirementstatus.Normalize(r.StatusText)
		if seen[r.StatusText] {
			continue
		}
		seen[r.StatusText] = true
		items = append(items, queryOptionItem{
			Value:       r.StatusText,
			DisplayName: r.StatusText,
		})
	}
	// 审查环节动态显示设计中，不要求模板本身包含这个文案。
	for _, status := range []string{"设计中", requirementstatus.ManualFollowupStatus} {
		if !seen[status] {
			items = append(items, queryOptionItem{Value: status, DisplayName: status})
		}
	}
	// 追加需求整体状态选项，搜索时走 status 字段逻辑
	for _, opt := range enums.RequirementStatusOptions {
		if opt.Value == "in_progress" {
			continue
		}
		items = append(items, queryOptionItem{
			Value:       opt.Value,
			DisplayName: opt.DisplayName,
		})
	}
	return items, nil
}

func toQueryOptionItems(options []enums.EnumOption) []queryOptionItem {
	items := make([]queryOptionItem, 0, len(options))
	for _, option := range options {
		items = append(items, queryOptionItem{
			Value:       option.Value,
			DisplayName: option.DisplayName,
		})
	}
	return items
}

// SearchQueryHandler 执行 QueryEngine AST 查询。
// POST /api/query/search
func SearchQueryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		entity := "known"
		defer func() {
			metrics.ObserveQuerySearchRequest(entity, time.Since(start))
		}()

		var req logic.QuerySearchRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		entity = req.Entity

		l := logic.NewSearchQueryLogic(r.Context(), svcCtx)
		resp, err := l.Search(&req)
		if err != nil {
			writeLifecycleCause(r, w, queryEntitySpaceErrorStatus(err), err)
			return
		}

		lifecyclehttp.WriteJSON(w, r, http.StatusOK, resp)
	}
}

// GroupsQueryHandler 执行 QueryEngine 分组统计（树 + count，不含实体行）。
// POST /api/query/groups
func GroupsQueryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req logic.QueryGroupsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}

		l := logic.NewSearchQueryLogic(r.Context(), svcCtx)
		resp, err := l.Groups(&req)
		if err != nil {
			writeLifecycleCause(r, w, queryEntitySpaceErrorStatus(err), err)
			return
		}

		lifecyclehttp.WriteJSON(w, r, http.StatusOK, resp)
	}
}

// CreateQueryViewHandler 创建查询视图。
// POST /api/query/views
func CreateQueryViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req logic.CreateQueryViewRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}

		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Create(&req)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}

		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// SaveAsQueryViewHandler 视图另存为（含快捷筛选深拷贝）。
// POST /api/query/views/:viewId/save-as
func SaveAsQueryViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterCollectionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId is required")
			return
		}
		var req logic.SaveAsQueryViewRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.SaveAs(path.ViewID, &req)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// ListQueryViewsHandler 预留。
func ListQueryViewsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req := logic.ListQueryViewsRequest{
			Entity:     strings.TrimSpace(r.URL.Query().Get("entity")),
			Scope:      strings.TrimSpace(r.URL.Query().Get("scope")),
			SpaceID:    strings.TrimSpace(r.URL.Query().Get("spaceId")),
			Tab:        strings.TrimSpace(r.URL.Query().Get("tab")),
			Keyword:    strings.TrimSpace(r.URL.Query().Get("keyword")),
			Page:       parseIntOrDefault(r.URL.Query().Get("page"), 1),
			PageSize:   parseIntOrDefault(r.URL.Query().Get("pageSize"), 20),
			OmitPinned: r.URL.Query().Get("omitPinned") == "true",
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.List(&req)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetQueryViewHandler 预留。
func GetQueryViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Get(path.ID)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// PatchQueryViewHandler 预留。
func PatchQueryViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req logic.PatchQueryViewRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Patch(path.ID, &req)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// DeleteQueryViewHandler 预留。
func DeleteQueryViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		if err := l.Delete(path.ID); err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"id": path.ID})
	}
}

// ListQueryViewQuickFiltersHandler 列出主视图下的快捷筛选。
// GET /api/query/views/:viewId/quick-filters
func ListQueryViewQuickFiltersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterCollectionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId is required")
			return
		}
		l := logic.NewQueryViewQuickFilterLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.List(path.ViewID)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewQuickFilterErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// CreateQueryViewQuickFilterHandler 创建快捷筛选。
// POST /api/query/views/:viewId/quick-filters
func CreateQueryViewQuickFilterHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterCollectionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId is required")
			return
		}
		var req logic.CreateQueryViewQuickFilterRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewQueryViewQuickFilterLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Create(path.ViewID, &req)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewQuickFilterErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// GetQueryViewQuickFilterHandler 获取快捷筛选详情。
// GET /api/query/views/:viewId/quick-filters/:id
func GetQueryViewQuickFilterHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId and id are required")
			return
		}
		l := logic.NewQueryViewQuickFilterLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Get(path.ViewID, path.ID)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewQuickFilterErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// PatchQueryViewQuickFilterHandler 编辑快捷筛选。
// PATCH /api/query/views/:viewId/quick-filters/:id
func PatchQueryViewQuickFilterHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId and id are required")
			return
		}
		var req logic.PatchQueryViewQuickFilterRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewQueryViewQuickFilterLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Patch(path.ViewID, path.ID, &req)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewQuickFilterErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// DeleteQueryViewQuickFilterHandler 软删快捷筛选。
// DELETE /api/query/views/:viewId/quick-filters/:id
func DeleteQueryViewQuickFilterHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId and id are required")
			return
		}
		l := logic.NewQueryViewQuickFilterLogic(lifecycleAPIContext(r), svcCtx)
		if err := l.Delete(path.ViewID, path.ID); err != nil {
			writeLifecycleCause(r, w, mapQueryViewQuickFilterErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"id": path.ID, "viewId": path.ViewID})
	}
}

// DuplicateQueryViewQuickFilterHandler 复制快捷筛选。
// POST /api/query/views/:viewId/quick-filters/:id/duplicate
func DuplicateQueryViewQuickFilterHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewQuickFilterPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ViewID) == "" || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "viewId and id are required")
			return
		}
		l := logic.NewQueryViewQuickFilterLogic(lifecycleAPIContext(r), svcCtx)
		resp, err := l.Duplicate(path.ViewID, path.ID)
		if err != nil {
			writeLifecycleCause(r, w, mapQueryViewQuickFilterErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func queryEntitySpaceErrorStatus(err error) int {
	switch {
	case errors.Is(err, logic.ErrFeedbackAuthenticationRequired):
		return http.StatusUnauthorized
	case errors.Is(err, logic.ErrQuerySpaceDenied), errors.Is(err, logic.ErrFeedbackReadDenied), errors.Is(err, logic.ErrFeedbackActionDenied):
		return http.StatusForbidden
	case errors.Is(err, logic.ErrQueryRequirementNotFound):
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}

func mapQueryViewErrorStatus(err error) int {
	switch {
	case errors.Is(err, queryviews.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, queryviews.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, gorm.ErrRecordNotFound):
		return http.StatusNotFound
	case logic.IsQueryViewNotFound(err):
		return http.StatusNotFound
	case err == logic.ErrPermUserGroupSpace:
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}

func mapQueryViewQuickFilterErrorStatus(err error) int {
	switch {
	case logic.IsQueryViewNotFound(err), logic.IsQueryViewQuickFilterNotFound(err):
		return http.StatusNotFound
	case err == logic.ErrPermUserGroupSpace:
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}

func parseIntOrDefault(raw string, defaultValue int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultValue
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return defaultValue
	}
	return n
}

// PinQueryViewHandler 置顶/取消置顶视图。
// POST /api/query/views/:id/pin   (置顶)
// DELETE /api/query/views/:id/pin (取消置顶)
func PinQueryViewHandler(svcCtx *svc.ServiceContext, pinned bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path queryViewPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		if err := l.SetPin(path.ID, pinned); err != nil {
			writeLifecycleCause(r, w, mapQueryViewErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"id": path.ID})
	}
}
