/**
 * @file internal/logic/query_search_logic.go
 * @module query-views
 * @description 查询鉴权、条件、游标与组合分组路径。
 * @owner black-fe, totoro-wbe
 */
package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/columnresolver"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryfeedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	querymission "gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	queryrelated "gateai_aicp/apps/backend/internal/queryengine/sources/related"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	queryreqbug "gateai_aicp/apps/backend/internal/queryengine/sources/requirement_bug"
	queryschedule "gateai_aicp/apps/backend/internal/queryengine/sources/schedule"
	queryworkitem "gateai_aicp/apps/backend/internal/queryengine/sources/workitem"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type QuerySearchRequest struct {
	GroupMode     string           `json:"groupMode,omitempty"`
	GroupPath     []QueryGroupPath `json:"groupPath,omitempty"`
	Entity        string           `json:"entity"`
	Filter        QueryFilterNode  `json:"filter"`
	Sort          []QuerySort      `json:"sort,omitempty"`
	Page          int              `json:"page,omitempty"`
	PageSize      int              `json:"pageSize,omitempty"`
	Cursor        string           `json:"cursor,omitempty"`
	SpaceID       string           `json:"spaceId,omitempty"`
	SpaceIDs      []string         `json:"spaceIds,omitempty"`
	RequirementID string           `json:"requirementId,omitempty"`
	FeedbackID    string           `json:"feedbackId,omitempty"`
}

type QueryFilterNode struct {
	Logic    string            `json:"logic,omitempty"`
	Children []QueryFilterNode `json:"children,omitempty"`
	Field    string            `json:"field,omitempty"`
	Operator string            `json:"operator,omitempty"`
	Value    any               `json:"value,omitempty"`
	// Dicts 叶子展示用：资源 ID → 名称；拼 search SQL 时忽略。
	Dicts map[string]string `json:"dicts,omitempty"`
}

type QuerySort struct {
	Key       string `json:"key"`
	Direction string `json:"direction"`
}

// QuerySearchPagination 收敛 search 响应中的分页相关字段。
type QuerySearchPagination struct {
	Page       int    `json:"page,omitempty"`
	PageSize   int    `json:"pageSize"`
	Total      int64  `json:"total"`
	NextCursor string `json:"nextCursor,omitempty"`
	HasMore    bool   `json:"hasMore"`
}

type QuerySearchResponse struct {
	Entity     string                       `json:"entity"`
	Items      []map[string]interface{}     `json:"items"`
	Dicts      map[string]map[string]string `json:"dicts"`
	Pagination QuerySearchPagination        `json:"pagination"`
}

type SearchQueryLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSearchQueryLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SearchQueryLogic {
	return &SearchQueryLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

var cstTimezone = time.FixedZone("UTC+8", 8*3600)

func (l *SearchQueryLogic) Search(req *QuerySearchRequest) (*QuerySearchResponse, error) {
	entityLabel := req.Entity
	if err := l.ensureQueryEntitySpaceAccess(req); err != nil {
		return nil, err
	}

	// Step 1. 分页模式校验：page 与 cursor 同一请求勿混用。
	cursorRaw := strings.TrimSpace(req.Cursor)
	if cursorRaw != "" && req.Page > 0 {
		return nil, fmt.Errorf("page and cursor cannot be used together")
	}

	// Step 2. 基础依赖校验：没有默认数据库连接时直接失败。
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// Step 3. 根据 entity 选择资源定义（字段、能力、resolver 由 queryengine 单一管理）。
	resource, err := getQueryResource(req.Entity)
	if err != nil {
		return nil, err
	}

	// Step 4. 分页参数归一化。
	// - page 模式：page + pageSize（默认 page=1）
	// - cursor 模式：pageSize + 可选 cursor
	useCursor := cursorRaw != "" && resource.Entity != "schedule"
	page := req.Page
	if !useCursor {
		if page <= 0 {
			page = 1
		}
	} else {
		page = 0
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 1000 {
		pageSize = 1000
	}

	// 日历是全量聚合视图，page/cursor 不裁剪底层任务集合。
	if resource.Entity == "schedule" {
		page = 1
	}

	// Step 5. 初始化构建状态：字段映射 + JOIN 去重容器。
	state := newQueryBuildState(resource)
	state.request = req

	buildFilterStageStart := time.Now()
	// Step 5.1 入参 key 统一校验：
	// - filter/sort 中出现的 key 必须已在资源字段定义中注册
	// - sort 必须满足 sortable capability
	if err := l.validateRequestKeys(req, state); err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
		return nil, err
	}

	// Step 5.2 filter 预处理：针对 schedule entity，将 assignee_group 节点展开为 assignee_user 节点。
	if req.Entity == "schedule" {
		if err := l.expandAssigneeGroupFilter(&req.Filter, req.SpaceID); err != nil {
			metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
			return nil, err
		}
	}

	// Step 6. 递归解析 AST 过滤树，产出 WHERE SQL + Args。
	whereSQL, whereArgs, err := l.buildFilterSQL(&req.Filter, state)
	if err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
		return nil, err
	}
	defaultWhereSQL, defaultWhereArgs, err := l.buildDefaultFilterSQL(req, resource, state)
	if err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
		return nil, err
	}
	whereSQL, whereArgs = mergeWhereClause(whereSQL, whereArgs, defaultWhereSQL, defaultWhereArgs)
	if len(req.GroupPath) > 0 {
		if req.GroupMode != "combination" {
			return nil, fmt.Errorf("groupPath requires combination mode")
		}
		pathSQL, pathArgs, err := l.viewGroupPathSQL(req, resource, req.GroupPath)
		if err != nil {
			return nil, err
		}
		whereSQL, whereArgs = mergeWhereClause(whereSQL, whereArgs, pathSQL, pathArgs)
	}

	db := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(fmt.Sprintf("%s %s", resource.Table, resource.Alias))

	// Step 7. 处理 sort：业务字段 + 最终主键 tie-breaker（供 cursor keyset）。
	// 分组聚合已迁到 POST /api/query/groups，Search 不再接收/处理 groupBy。
	resolvedSorts := make([]resolvedSearchSort, 0, len(req.Sort))
	sortExprs := make([]string, 0, len(req.Sort))
	for _, s := range req.Sort {
		key := strings.TrimSpace(s.Key)
		field, ok := state.fieldMap[key]
		if !ok {
			metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
			return nil, fmt.Errorf("sort.key %s not found", s.Key)
		}
		if !field.Capability.Sortable {
			metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
			return nil, fmt.Errorf("field %s does not support sort", s.Key)
		}

		dir := "ASC"
		if strings.EqualFold(s.Direction, "desc") {
			dir = "DESC"
		}

		// 需求业务线排序也看 RequirementBusinessReadFromTable，避免筛选用新表、排序仍按旧列。
		resolved, err := l.requirementBusinessFieldResolver(resource.Entity, key, field.Resolver).Resolve(queryengine.ResolveContext{
			ResourceAlias: resource.Alias,
			SortDirection: dir,
		})
		if err != nil {
			metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
			return nil, err
		}

		// 一对多字段优先用 SortExpression（标量子查询）排序，避免 JOIN 放大后 DISTINCT 压不掉重复行。
		expr := resolved.Expression
		if sortExpr := strings.TrimSpace(resolved.SortExpression); sortExpr != "" {
			expr = sortExpr
		} else {
			state.addJoins(resolved.Joins)
		}
		resolvedSorts = append(resolvedSorts, resolvedSearchSort{Key: key, Expr: expr, Dir: dir})
		sortExprs = append(sortExprs, expr)
		db = db.Order(fmt.Sprintf("%s %s NULLS LAST", expr, dir))
	}
	idDir := "ASC"
	if len(resolvedSorts) > 0 {
		idDir = resolvedSorts[len(resolvedSorts)-1].Dir
	}
	idExpr := fmt.Sprintf("%s.id", resource.Alias)
	db = db.Order(fmt.Sprintf("%s %s", idExpr, idDir))

	// total 始终按「过滤后全集」统计，不含 cursor keyset。
	countWhereSQL, countWhereArgs := whereSQL, whereArgs
	if useCursor {
		cursor, err := decodeQuerySearchCursor(cursorRaw)
		if err != nil {
			metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
			return nil, err
		}
		keysetSQL, keysetArgs, err := buildKeysetAfterClause(resolvedSorts, idExpr, cursor)
		if err != nil {
			metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))
			return nil, err
		}
		whereSQL, whereArgs = mergeWhereClause(whereSQL, whereArgs, keysetSQL, keysetArgs)
	}

	// Step 8. 注入 JOIN，再挂 WHERE。
	for _, join := range state.joinList() {
		db = db.Joins(fmt.Sprintf("%s JOIN %s %s ON %s", join.Type, join.Table, join.Alias, join.On))
	}
	if whereSQL != "" {
		db = db.Where(whereSQL, whereArgs...)
	}
	metrics.ObserveQuerySearchStage(entityLabel, "build_filter", time.Since(buildFilterStageStart))

	// Step 9. 分页查询。cursor 模式多取 1 条判定 hasMore；page 模式用 offset。
	fetchLimit := pageSize
	offset := 0
	if useCursor {
		fetchLimit = pageSize + 1
	} else {
		offset = (page - 1) * pageSize
	}
	selectParts := []string{fmt.Sprintf("%s.*", resource.Alias)}
	if resource.Entity == "feedback" {
		selectParts = append(selectParts, queryfeedback.BusinessNameExpression+" AS business_name", queryfeedback.CurrentAssigneesExpression+" AS current_assignees")
	}
	for i, expr := range sortExprs {
		selectParts = append(selectParts, fmt.Sprintf("%s AS __qe_sort_%d", expr, i))
	}
	db = db.Select(strings.Join(selectParts, ", ")).Distinct()

	dryRunQuery := applyQuerySearchPagination(db.Session(&gorm.Session{DryRun: true}), resource.Entity, offset, fetchLimit).Find(&[]map[string]interface{}{})
	listSQL := dryRunQuery.Statement.SQL.String()
	listVars := dryRunQuery.Statement.Vars
	sql := renderExecutableSQL(listSQL, listVars)
	userID, _ := GetUserIDFromCtx(l.ctx)
	userName, _ := l.ctx.Value(ctxkey.SsoUsernameKey).(string)
	requestBody := "{}"
	if payload, err := json.Marshal(req); err == nil {
		requestBody = string(payload)
	}
	l.Infof("query/search list user_id=%s user_name=%s request_body=%s vars=%v executableSql=%s", userID, userName, requestBody, listVars, sql)

	listQueryStageStart := time.Now()
	rawItems := make([]map[string]interface{}, 0)
	if err := applyQuerySearchPagination(db, resource.Entity, offset, fetchLimit).Scan(&rawItems).Error; err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "list_query", time.Since(listQueryStageStart))
		return nil, err
	}
	metrics.ObserveQuerySearchStage(entityLabel, "list_query", time.Since(listQueryStageStart))

	hasMore := false
	if useCursor {
		if len(rawItems) > pageSize {
			hasMore = true
			rawItems = rawItems[:pageSize]
		}
	}

	// Step 10. 统计 total。
	countQueryStageStart := time.Now()
	total, err := l.countTotal(resource, countWhereSQL, countWhereArgs, state)
	if err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "count_query", time.Since(countQueryStageStart))
		return nil, err
	}
	metrics.ObserveQuerySearchStage(entityLabel, "count_query", time.Since(countQueryStageStart))
	if resource.Entity == "schedule" {
		pageSize = len(rawItems)
	} else if !useCursor {
		hasMore = int64(page*pageSize) < total
	}

	var nextCursor string
	if hasMore && len(rawItems) > 0 {
		cursorOut, err := buildCursorFromRow(resolvedSorts, rawItems[len(rawItems)-1])
		if err != nil {
			return nil, err
		}
		nextCursor, err = encodeQuerySearchCursor(cursorOut)
		if err != nil {
			return nil, err
		}
	}

	aggregateStageStart := time.Now()
	items := rawItems
	if resource.Entity == "schedule" {
		filterUserIDs := extractAssigneeUserIDs(&req.Filter)
		items, err = l.aggregateScheduleData(items, req.Filter, filterUserIDs, mergeSpaceIDs(req.SpaceID, req.SpaceIDs))
	} else {
		items, err = l.aggregateSearchItems(resource.Entity, items)
	}
	if err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "aggregate", time.Since(aggregateStageStart))
		return nil, err
	}
	// 清理查询引擎内部排序辅助列，避免泄漏到 API 响应。
	items = stripInternalSearchColumns(items)
	if req.FeedbackID != "" {
		projectFeedbackLinkCandidates(items)
	} else if resource.Entity == "requirement" {
		if err := l.loadRelatedRequirementColumn(req, items); err != nil {
			metrics.ObserveQuerySearchStage(entityLabel, "aggregate", time.Since(aggregateStageStart))
			return nil, err
		}
	}
	metrics.ObserveQuerySearchStage(entityLabel, "aggregate", time.Since(aggregateStageStart))

	dictsStageStart := time.Now()
	dicts, err := queryengine.BuildColumnDicts(
		l.ctx,
		resource.Entity,
		items,
		resource.Fields,
		columnresolver.NewRegistry(l.svcCtx.DefaultDB),
		nil,
	)
	if err != nil {
		metrics.ObserveQuerySearchStage(entityLabel, "build_dicts", time.Since(dictsStageStart))
		return nil, err
	}
	metrics.ObserveQuerySearchStage(entityLabel, "build_dicts", time.Since(dictsStageStart))
	if dicts == nil {
		dicts = map[string]map[string]string{}
	}

	return &QuerySearchResponse{
		Entity: resource.Entity,
		Items:  items,
		Dicts:  dicts,
		Pagination: QuerySearchPagination{
			Page:       page,
			PageSize:   pageSize,
			Total:      total,
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

func (l *SearchQueryLogic) aggregateSearchItems(entity string, rows []map[string]interface{}) ([]map[string]interface{}, error) {
	if entity == "feedback" {
		return feedbackQueryItems(rows), nil
	}
	if len(rows) == 0 {
		return rows, nil
	}

	// Collect all IDs and their positions
	type idPos struct {
		id  string
		idx int
	}
	var positions []idPos
	idSet := make(map[string]struct{})
	for i, row := range rows {
		if id, ok := extractRowID(row); ok {
			positions = append(positions, idPos{id: id, idx: i})
			idSet[id] = struct{}{}
		}
	}
	if len(positions) == 0 {
		return rows, nil
	}

	// Build deduplicated ID list
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}

	// Batch fetch via BatchAPILogic
	batchLogic := NewBatchAPILogic(l.ctx, l.svcCtx)
	var batchMap map[string]any
	var err error

	switch strings.TrimSpace(entity) {
	case "requirement":
		batchMap, err = batchLogic.BatchGetRequirementItems(ids)
	case "project":
		batchMap, err = batchLogic.BatchGetProjects(ids)
	case "bug", "requirement_bug":
		batchMap, err = batchLogic.BatchGetBugs(ids)
	case "work_item":
		batchMap, err = batchLogic.BatchGetWorkItems(ids)
	case "mission":
		batchMap, err = batchLogic.BatchGetMissions(ids)
	default:
		return rows, nil
	}
	if err != nil {
		return nil, err
	}

	// Map results back to original row positions
	result := make([]map[string]interface{}, len(rows))
	copy(result, rows)
	for _, pos := range positions {
		if item, ok := batchMap[pos.id]; ok {
			itemMap, err := toMap(item)
			if err != nil {
				continue
			}
			result[pos.idx] = itemMap
		}
	}
	return result, nil
}

func extractRowID(row map[string]interface{}) (string, bool) {
	raw, ok := row["id"]
	if !ok || raw == nil {
		return "", false
	}
	switch v := raw.(type) {
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return "", false
		}
		return v, true
	case []byte:
		s := strings.TrimSpace(string(v))
		if s == "" {
			return "", false
		}
		return s, true
	default:
		s := strings.TrimSpace(fmt.Sprintf("%v", v))
		if s == "" || s == "<nil>" {
			return "", false
		}
		return s, true
	}
}

func toMap(v any) (map[string]interface{}, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := make(map[string]interface{})
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func stripInternalSearchColumns(items []map[string]interface{}) []map[string]interface{} {
	if len(items) == 0 {
		return items
	}
	for _, item := range items {
		for key := range item {
			if strings.HasPrefix(key, "__qe_sort_") {
				delete(item, key)
			}
		}
	}
	return items
}

func (l *SearchQueryLogic) countTotal(resource queryengine.Resource, whereSQL string, whereArgs []any, state *queryBuildState) (int64, error) {
	db := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(fmt.Sprintf("%s %s", resource.Table, resource.Alias))
	for _, join := range state.joinList() {
		db = db.Joins(fmt.Sprintf("%s JOIN %s %s ON %s", join.Type, join.Table, join.Alias, join.On))
	}
	if whereSQL != "" {
		db = db.Where(whereSQL, whereArgs...)
	}

	distinctIDExpr := fmt.Sprintf("%s.id", resource.Alias)
	dryRunCount := db.Session(&gorm.Session{DryRun: true}).Distinct(distinctIDExpr)
	var dryTotal int64
	dryRunCount = dryRunCount.Count(&dryTotal)
	countSQL := dryRunCount.Statement.SQL.String()
	countVars := dryRunCount.Statement.Vars
	l.Infof("query/search count sql=%s vars=%v executableSql=%s", countSQL, countVars, renderExecutableSQL(countSQL, countVars))

	var total int64
	if err := db.Distinct(distinctIDExpr).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func (l *SearchQueryLogic) buildFilterSQL(node *QueryFilterNode, state *queryBuildState) (string, []any, error) {
	if node == nil {
		return "", nil, nil
	}
	if len(node.Children) == 0 && strings.TrimSpace(node.Field) == "" {
		return "", nil, nil
	}

	if len(node.Children) > 0 {
		logic := strings.ToUpper(strings.TrimSpace(node.Logic))
		if logic != "AND" && logic != "OR" {
			return "", nil, fmt.Errorf("invalid filter logic: %s", node.Logic)
		}

		parts := make([]string, 0, len(node.Children))
		args := make([]any, 0)
		for _, child := range node.Children {
			part, childArgs, err := l.buildFilterSQL(&child, state)
			if err != nil {
				return "", nil, err
			}
			if part == "" {
				continue
			}
			parts = append(parts, part)
			args = append(args, childArgs...)
		}
		if len(parts) == 0 {
			return "", nil, nil
		}
		return "(" + strings.Join(parts, " "+logic+" ") + ")", args, nil
	}

	key := strings.TrimSpace(node.Field)
	field, ok := state.fieldMap[key]
	if !ok {
		return "", nil, fmt.Errorf("field %s not found", node.Field)
	}
	if !field.Capability.Filterable {
		return "", nil, fmt.Errorf("field %s does not support filter", node.Field)
	}

	if field.Related != nil {
		return l.buildRelatedFilterSQL(node, state)
	}

	opType := operator.OperatorType(strings.TrimSpace(node.Operator))
	value := node.Value
	if field.DataType == fieldtype.FieldMine {
		currentUserID, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			return "", nil, err
		}
		// FieldMine 为快捷筛选：默认转成 equals(currentUserID)。
		opType = operator.OpEquals
		value = currentUserID
	}
	value = normalizeFilterValueByFieldType(field.DataType, value)
	if field.DataType == fieldtype.FieldUser {
		var err error
		value, err = l.resolveCurrentUserFilterValue(value)
		if err != nil {
			return "", nil, err
		}
	}

	if queryengine.IsSelectionField(field) {
		selectionOp := opType
		// Existing tag filters may store equals with an ID array (any match).
		if _, collection := field.Resolver.(queryengine.ManyToManyIDResolver); collection && value != nil && (opType == operator.OpEquals || opType == operator.OpNotEquals) {
			kind := reflect.ValueOf(value).Kind()
			if kind == reflect.Slice || kind == reflect.Array {
				selectionOp = operator.OpIn
			}
		}
		var err error
		value, err = queryengine.NormalizeSelectionFilterValue(field.DataType, selectionOp, value)
		if err != nil {
			return "", nil, fmt.Errorf("field %s: %w", key, err)
		}
	}

	// current_visible_node 兼容需求整体状态枚举与模板状态文本的混合筛选。
	// 分组与筛选共用 CurrentVisibleNodeResolver：终态映射为 completed/terminated，
	// 避免 current_visible_node_id 残留旧节点 status_text 导致 groups count 与 search 不一致。
	if key == "current_visible_node" {
		condition, args, ok := buildCurrentVisibleNodeStatusCondition(opType, value, state)
		if ok {
			return condition, args, nil
		}
	}

	if !supportsOperator(field.Capability.Operators, opType) {
		return "", nil, fmt.Errorf("operator %s not supported by field %s", node.Operator, node.Field)
	}

	if queryengine.IsNumericFilterField(field) {
		if err := queryengine.ValidateNumericFilterValue(opType, value); err != nil {
			return "", nil, fmt.Errorf("field %s: %w", key, err)
		}
	}

	// 筛选在查出列表之前完成，不能事后替换命中集合。配置指向新表时，这里直接改 JOIN / 子查询。
	if hierarchyResolver, ok := l.requirementBusinessFieldResolver(state.resource.Entity, key, field.Resolver).(queryengine.BusinessHierarchyResolver); ok {
		base, err := hierarchyResolver.BaseResolver.Resolve(queryengine.ResolveContext{ResourceAlias: state.resource.Alias})
		if err != nil {
			return "", nil, err
		}
		if len(base.Joins) > 0 {
			return buildJoinedBusinessSelection(state.resource, hierarchyResolver, opType, value)
		}
		condition, args, joins, err := buildBusinessHierarchyCondition(
			hierarchyResolver,
			opType,
			value,
			queryengine.ResolveContext{ResourceAlias: state.resource.Alias},
		)
		if err != nil {
			return "", nil, err
		}
		state.addJoins(joins)
		return condition, args, nil
	}

	// 逗号分隔多值：筛选用 EXISTS/NOT EXISTS（按 token），不要 Resolve+JOIN 再 equals，
	// 否则多值行在 not_equals/all_not_in 下会被错误排除/保留。
	if csvResolver, ok := field.Resolver.(queryengine.CommaSeparatedTextResolver); ok {
		condition, args, err := buildCommaSeparatedTextCondition(
			csvResolver,
			opType,
			value,
			queryengine.ResolveContext{ResourceAlias: state.resource.Alias},
		)
		if err != nil {
			return "", nil, err
		}
		return condition, args, nil
	}

	if filterResolver, ok := field.Resolver.(queryengine.FilterSQLResolver); ok {
		condition, args, err := filterResolver.BuildFilterSQL(
			queryengine.ResolveContext{ResourceAlias: state.resource.Alias},
			opType,
			value,
		)
		if err != nil {
			return "", nil, err
		}
		return condition, args, nil
	}

	resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: state.resource.Alias})
	if err != nil {
		return "", nil, err
	}
	if field.DataType == fieldtype.FieldUser && len(resolved.Joins) > 0 {
		return buildJoinedUserSelection(state.resource, field.Resolver, opType, value)
	}
	opImpl, ok := operator.GetOperator(opType)
	if !ok {
		return "", nil, fmt.Errorf("operator %s not implemented", node.Operator)
	}

	state.addJoins(resolved.Joins)

	// FieldMine 的 resolver 允许直接返回带占位符的完整条件表达式，
	// 例如 "(rp.user_id = ? OR r.created_by = ?)"。
	// 这类表达式不再走 operator.Build，统一用当前用户 ID 填充全部占位符。
	if field.DataType == fieldtype.FieldMine && strings.Contains(resolved.Expression, "?") {
		placeholderCount := strings.Count(resolved.Expression, "?")
		args := make([]any, 0, placeholderCount)
		for i := 0; i < placeholderCount; i++ {
			args = append(args, value)
		}
		return resolved.Expression, args, nil
	}

	// FieldKeyword 与 FieldMine 类似，resolver 返回带 ? 占位符的 EXISTS 子查询模板，
	// 由当前 value（已由 normalizeKeywordValue 加了 %keyword% 通配符）填充全部 ?。
	if field.DataType == fieldtype.FieldKeyword && strings.Contains(resolved.Expression, "?") {
		placeholderCount := strings.Count(resolved.Expression, "?")
		args := make([]any, 0, placeholderCount)
		for i := 0; i < placeholderCount; i++ {
			args = append(args, value)
		}
		return resolved.Expression, args, nil
	}

	if (field.DataType == fieldtype.FieldDate || field.DataType == fieldtype.FieldTimestamptz) && opType != operator.OpDateRangeOverlap {
		return queryengine.BuildTemporalFilterSQL(resolved.Expression, field.DataType, opType, node.Value)
	}

	// is_empty / is_not_empty：非文本列只能用 IS NULL，不能拼 = ''（timestamptz/date/uuid 会 22007）。
	if opType == operator.OpIsEmpty || opType == operator.OpIsNotEmpty {
		if queryengine.IsSelectionField(field) {
			return operator.BuildEmptyCheck("NULLIF(btrim(CAST("+resolved.Expression+" AS text)), '')", opType, value, false)
		}
		treatBlankString := field.DataType == fieldtype.FieldText
		condition, args, err := operator.BuildEmptyCheck(resolved.Expression, opType, value, treatBlankString)
		if err != nil {
			return "", nil, err
		}
		return condition, args, nil
	}

	condition, args, err := opImpl.Build(resolved.Expression, value)
	if err != nil {
		return "", nil, err
	}
	if field.Capability.NullInclusiveInequality {
		condition = operator.WrapNullInclusiveInequality(resolved.Expression, opType, condition)
	}
	return condition, args, nil
}

// buildCommaSeparatedTextCondition 按 trim 后的 token 匹配逗号串列。
// equals/in = 至少含一个目标 token；not_equals/all_not_in = 不含任一目标 token；
// is_empty = 没有 trim 后的非空 token，含 NULL、空串及仅逗号/空白。
func buildCommaSeparatedTextCondition(
	resolver queryengine.CommaSeparatedTextResolver,
	opType operator.OperatorType,
	value any,
	ctx queryengine.ResolveContext,
) (string, []any, error) {
	csvExpr, err := resolver.CSVExpression(ctx)
	if err != nil {
		return "", nil, err
	}
	tokenSource := fmt.Sprintf("unnest(string_to_array(COALESCE(%s, ''), ',')) AS u(x)", csvExpr)
	if operator.IsCollectionOperator(opType) {
		return queryengine.BuildCollectionFilterSQL("SELECT NULLIF(btrim(u.x), '') AS value FROM "+tokenSource, opType, value)
	}

	switch opType {
	case operator.OpIsEmpty:
		return "NOT EXISTS (SELECT 1 FROM " + tokenSource + " WHERE btrim(u.x) <> '')", nil, nil
	case operator.OpIsNotEmpty:
		return "EXISTS (SELECT 1 FROM " + tokenSource + " WHERE btrim(u.x) <> '')", nil, nil
	case operator.OpEquals:
		token, err := csvTokenString(value)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM %s WHERE btrim(u.x) = ?)`,
			tokenSource,
		), []any{token}, nil
	case operator.OpNotEquals:
		token, err := csvTokenString(value)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf(
			`NOT EXISTS (SELECT 1 FROM %s WHERE btrim(u.x) = ?)`,
			tokenSource,
		), []any{token}, nil
	case operator.OpIn:
		values, err := csvTokenStrings(value)
		if err != nil {
			return "", nil, err
		}
		if len(values) == 0 {
			return "", nil, fmt.Errorf("in expects non-empty array")
		}
		placeholders := makeQuestionMarks(len(values))
		args := make([]any, len(values))
		for i, v := range values {
			args[i] = v
		}
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM %s WHERE btrim(u.x) IN (%s))`,
			tokenSource, placeholders,
		), args, nil
	case operator.OpAllNotIn:
		values, err := csvTokenStrings(value)
		if err != nil {
			return "", nil, err
		}
		if len(values) == 0 {
			return "", nil, fmt.Errorf("all_not_in expects non-empty array")
		}
		placeholders := makeQuestionMarks(len(values))
		args := make([]any, len(values))
		for i, v := range values {
			args[i] = v
		}
		return fmt.Sprintf(
			`NOT EXISTS (SELECT 1 FROM %s WHERE btrim(u.x) IN (%s))`,
			tokenSource, placeholders,
		), args, nil
	default:
		return "", nil, fmt.Errorf("operator %s not supported by comma-separated text field", opType)
	}
}

func csvTokenString(value any) (string, error) {
	if value == nil {
		return "", fmt.Errorf("token value is nil")
	}
	switch v := value.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return "", fmt.Errorf("token value is empty")
		}
		return s, nil
	default:
		s := strings.TrimSpace(fmt.Sprint(v))
		if s == "" || s == "<nil>" {
			return "", fmt.Errorf("token value is empty")
		}
		return s, nil
	}
}

func csvTokenStrings(value any) ([]string, error) {
	raw, err := toAnySlice(value)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		token, err := csvTokenString(item)
		if err != nil {
			return nil, err
		}
		out = append(out, token)
	}
	return out, nil
}

func buildBusinessHierarchyCondition(
	resolver queryengine.BusinessHierarchyResolver,
	opType operator.OperatorType,
	value any,
	ctx queryengine.ResolveContext,
) (string, []any, []queryengine.Join, error) {
	// 筛选必须按业务线 UUID 匹配（options / groups.value 都是 id）。
	// ResolveHierarchy 的 Leaf/ParentExpression 当前是 name（供排序），不能直接用于 filter。
	parentID, leafID, baseExpr, joins, err := businessHierarchyIDExprs(resolver, ctx)
	if err != nil {
		return "", nil, nil, err
	}
	// 与 groups 对齐：筛选按叶子业务线匹配，不再父子互通。
	// 叶子缺失时回退基列值，兼容历史脏数据。
	targetExpr := fmt.Sprintf("COALESCE(%s, %s)", leafID, baseExpr)
	_ = parentID

	switch opType {
	case operator.OpEquals:
		return fmt.Sprintf("(%s = ?)", targetExpr), []any{value}, joins, nil
	case operator.OpNotEquals:
		return fmt.Sprintf(
			"(%s <> ? OR %s IS NULL)",
			targetExpr, targetExpr,
		), []any{value}, joins, nil
	case operator.OpIn:
		values, err := toAnySlice(value)
		if err != nil {
			return "", nil, nil, err
		}
		if len(values) == 0 {
			return "", nil, nil, fmt.Errorf("in expects non-empty array")
		}
		placeholders := makeQuestionMarks(len(values))
		return fmt.Sprintf(
			"(%s IN (%s))",
			targetExpr, placeholders,
		), values, joins, nil
	case operator.OpAllNotIn:
		values, err := toAnySlice(value)
		if err != nil {
			return "", nil, nil, err
		}
		if len(values) == 0 {
			return "", nil, nil, fmt.Errorf("all_not_in expects non-empty array")
		}
		placeholders := makeQuestionMarks(len(values))
		return fmt.Sprintf(
			"(%s NOT IN (%s) OR %s IS NULL)",
			targetExpr, placeholders, targetExpr,
		), values, joins, nil
	default:
		// 兜底：复用 resolver 的默认表达式，避免未知操作符失效。
		resolved, err := resolver.Resolve(ctx)
		if err != nil {
			return "", nil, nil, err
		}
		opImpl, ok := operator.GetOperator(opType)
		if !ok {
			return "", nil, nil, fmt.Errorf("operator %s not implemented", opType)
		}
		condition, args, err := opImpl.Build(resolved.Expression, value)
		if err != nil {
			return "", nil, nil, err
		}
		return condition, args, resolved.Joins, nil
	}
}

// businessHierarchyIDExprs 返回父/叶子/基列的 UUID 文本表达式与 JOIN。
// 不改 BusinessHierarchyResolver：其 Resolve() 仍按 name 排序；筛选/分组单独用 id。
func businessHierarchyIDExprs(
	resolver queryengine.BusinessHierarchyResolver,
	ctx queryengine.ResolveContext,
) (parentID, leafID, baseExpr string, joins []queryengine.Join, err error) {
	hierarchy, err := resolver.ResolveHierarchy(ctx)
	if err != nil {
		return "", "", "", nil, err
	}
	leafAlias := resolver.LeafAlias
	if leafAlias == "" {
		leafAlias = "biz_leaf"
	}
	parentAlias := resolver.ParentAlias
	if parentAlias == "" {
		parentAlias = leafAlias + "_parent"
	}
	return fmt.Sprintf("%s.id::text", parentAlias),
		fmt.Sprintf("%s.id::text", leafAlias),
		hierarchy.BaseExpression,
		hierarchy.Joins,
		nil
}

// businessHierarchyGroupExpression 分组用：按叶子业务线分组，value 为 UUID。
// 约定：分组口径不再把二级业务线归并到一级；若叶子缺失再回退基列值。
func businessHierarchyGroupExpression(
	resolver queryengine.BusinessHierarchyResolver,
	ctx queryengine.ResolveContext,
) (string, []queryengine.Join, error) {
	parentID, leafID, baseExpr, joins, err := businessHierarchyIDExprs(resolver, ctx)
	if err != nil {
		return "", nil, err
	}
	_ = parentID // 分组不使用父级归并；保留 ID 解析逻辑供筛选路径复用。
	return fmt.Sprintf("COALESCE(%s, %s)", leafID, baseExpr), joins, nil
}

func toAnySlice(value any) ([]any, error) {
	if value == nil {
		return nil, fmt.Errorf("array value is nil")
	}
	if values, ok := value.([]any); ok {
		return values, nil
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, fmt.Errorf("value is not array")
	}
	result := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		result[i] = rv.Index(i).Interface()
	}
	return result, nil
}

func makeQuestionMarks(n int) string {
	if n <= 0 {
		return ""
	}
	parts := make([]string, n)
	for i := 0; i < n; i++ {
		parts[i] = "?"
	}
	return strings.Join(parts, ", ")
}

func supportsOperator(ops []operator.OperatorMeta, target operator.OperatorType) bool {
	for _, op := range ops {
		if op.Operator == target {
			return true
		}
	}
	return false
}

func normalizeFilterValueByFieldType(dataType fieldtype.FieldType, value any) any {
	switch dataType {
	case fieldtype.FieldDate:
		return normalizeDateFilterValue(value)
	case fieldtype.FieldKeyword:
		return normalizeKeywordValue(value)
	default:
		return value
	}
}

func normalizeKeywordValue(value any) any {
	if s, ok := value.(string); ok {
		return "%" + strings.TrimSpace(s) + "%"
	}
	return value
}

func normalizeDateFilterValue(value any) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = normalizeDateFilterValue(v[i])
		}
		return out
	case string:
		return normalizeDateStringToCST(v)
	case time.Time:
		return v.In(cstTimezone).Format("2006-01-02")
	default:
		return value
	}
}

func normalizeDateStringToCST(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return raw
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if parsed, err := time.Parse(layout, s); err == nil {
			return parsed.In(cstTimezone).Format("2006-01-02")
		}
	}
	if parsed, err := time.ParseInLocation("2006-01-02", s, cstTimezone); err == nil {
		return parsed.Format("2006-01-02")
	}
	return raw
}

func getQueryResource(entity string) (queryengine.Resource, error) {
	resource, err := getBaseQueryResource(entity)
	if err != nil {
		return resource, err
	}
	return queryrelated.WithFields(resource), nil
}

func getBaseQueryResource(entity string) (queryengine.Resource, error) {
	switch strings.TrimSpace(entity) {
	case "feedback":
		return queryfeedback.FeedbackResource, nil
	case "requirement":
		return queryrequirement.ViewGroupingResource(), nil
	case "bug":
		return querybug.BugResource, nil
	case "requirement_bug":
		return queryreqbug.RequirementBugResource, nil
	case "project":
		return queryproject.ProjectResource, nil
	case "work_item":
		return queryworkitem.WorkItemResource, nil
	case "mission":
		return querymission.MissionResource, nil
	case "schedule":
		return queryschedule.ScheduleResource, nil
	default:
		return queryengine.Resource{}, fmt.Errorf("unsupported entity: %s", entity)
	}
}

type queryBuildState struct {
	request  *QuerySearchRequest
	resource queryengine.Resource
	fieldMap map[string]*queryengine.Field
	joins    []queryengine.Join
	joinSeen map[string]struct{}
}

func newQueryBuildState(resource queryengine.Resource) *queryBuildState {
	fieldMap := make(map[string]*queryengine.Field, len(resource.Fields))
	for _, f := range resource.Fields {
		fieldMap[f.Key] = f
	}
	return &queryBuildState{
		resource: resource,
		fieldMap: fieldMap,
		joins:    make([]queryengine.Join, 0),
		joinSeen: make(map[string]struct{}),
	}
}

func (s *queryBuildState) addJoins(joins []queryengine.Join) {
	for _, j := range joins {
		key := j.Alias
		if key == "" {
			key = strings.Join([]string{j.Type, j.Table, j.Alias, j.On}, "|")
		}
		if _, exists := s.joinSeen[key]; exists {
			continue
		}
		s.joinSeen[key] = struct{}{}
		s.joins = append(s.joins, j)
	}
}

func (s *queryBuildState) joinList() []queryengine.Join {
	list := make([]queryengine.Join, len(s.joins))
	copy(list, s.joins)
	return list
}

func (l *SearchQueryLogic) validateRequestKeys(req *QuerySearchRequest, state *queryBuildState) error {
	filterKeys, err := collectFilterKeys(&req.Filter)
	if err != nil {
		return err
	}
	for _, key := range filterKeys {
		field, ok := state.fieldMap[key]
		if !ok {
			return fmt.Errorf("field %s not found", key)
		}
		if !field.Capability.Filterable {
			return fmt.Errorf("[%s]暂不支持筛选,请去掉后重试", field.Label)
		}
	}

	for _, s := range req.Sort {
		key := strings.TrimSpace(s.Key)
		if key == "" {
			return fmt.Errorf("sort.key is required")
		}
		field, ok := state.fieldMap[key]
		if !ok {
			return fmt.Errorf("sort.key %s not found", key)
		}
		if !field.Capability.Sortable {
			return fmt.Errorf("field %s does not support sort", key)
		}
	}

	return nil
}

func collectFilterKeys(node *QueryFilterNode) ([]string, error) {
	if node == nil {
		return nil, nil
	}
	if len(node.Children) == 0 && strings.TrimSpace(node.Field) == "" {
		return nil, nil
	}

	if len(node.Children) > 0 {
		keys := make([]string, 0)
		for _, child := range node.Children {
			childKeys, err := collectFilterKeys(&child)
			if err != nil {
				return nil, err
			}
			keys = append(keys, childKeys...)
		}
		return keys, nil
	}

	key := strings.TrimSpace(node.Field)
	if key == "" {
		return nil, fmt.Errorf("field is required")
	}
	return []string{key}, nil
}

func (l *SearchQueryLogic) buildDefaultFilterSQL(req *QuerySearchRequest, resource queryengine.Resource, state *queryBuildState) (string, []any, error) {
	if req.FeedbackID != "" {
		return l.feedbackLinkCandidateFilter(req)
	}
	if resource.Entity == "feedback" {
		return l.buildFeedbackSpaceScope(req)
	}
	if len(resource.DefaultFields) == 0 {
		return "", nil, nil
	}

	parts := make([]string, 0, len(resource.DefaultFields))
	args := make([]any, 0, len(resource.DefaultFields))
	for _, defaultField := range resource.DefaultFields {
		if defaultField == nil {
			continue
		}

		// 业务线权限：SQL 口径按 entity 对齐对应 List API，参数来自 GetListScope。
		if strings.TrimSpace(defaultField.Key) == "auth_business_ids" {
			condition, condArgs, enabled, err := l.buildAuthBusinessScopeFilter(resource.Entity)
			if err != nil {
				return "", nil, err
			}
			if !enabled {
				continue
			}
			parts = append(parts, condition)
			args = append(args, condArgs...)
			continue
		}

		// space_id：合并 spaceId + spaceIds 后生成对应条件，避免默认模板的 = ? 与 pq.Array 不兼容。
		if strings.TrimSpace(defaultField.Key) == "space_id" {
			spaceIDs := mergeSpaceIDs(req.SpaceID, req.SpaceIDs)
			if len(spaceIDs) == 0 {
				continue
			}
			// 不同 entity 的 space_id 默认条件模板结构不同，分别处理。
			switch resource.Entity {
			case "project":
				// p.space_id = ? → p.space_id IN (?, ...)
				placeholders := makeQuestionMarks(len(spaceIDs))
				qa := make([]any, len(spaceIDs))
				for i, id := range spaceIDs {
					qa[i] = id
				}
				parts = append(parts, fmt.Sprintf("p.space_id IN (%s)", placeholders))
				args = append(args, qa...)

			case "requirement":
				// r.project_id IN (SELECT id FROM projects WHERE deleted_at IS NULL AND space_id IN (...))
				placeholders := makeQuestionMarks(len(spaceIDs))
				qa := make([]any, len(spaceIDs))
				for i, id := range spaceIDs {
					qa[i] = id
				}
				parts = append(parts, fmt.Sprintf(
					"r.project_id IN (SELECT id FROM projects WHERE deleted_at IS NULL AND space_id IN (%s))",
					placeholders,
				))
				args = append(args, qa...)

			case "bug":
				// 原模板: EXISTS (SELECT 1 FROM (SELECT ?::text AS sid) s WHERE b.space_id::text = s.sid OR ...)
				// 多空间: 把 sid 集合改为 unnest(ARRAY[...]) 子查询
				placeholders := makeQuestionMarks(len(spaceIDs))
				qa := make([]any, len(spaceIDs))
				for i, id := range spaceIDs {
					qa[i] = id
				}
				parts = append(parts, fmt.Sprintf(
					`EXISTS (
						SELECT 1 FROM (SELECT unnest(ARRAY[%s]::text[]) AS sid) s
						WHERE b.space_id::text = s.sid
							OR (b.space_id IS NULL AND `+model.BugPrimaryBusinessInSpaceSQL("b.primary_business_id::text", "s.sid")+`)
					)`,
					placeholders,
				))
				args = append(args, qa...)

			case "work_item":
				// work_item 的 space_id 是通过 bug_work_items 关联的子查询。
				// 直接用 resource.Alias 和 resolver 表达式推导。
				resolved, err := defaultField.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: resource.Alias})
				if err != nil {
					return "", nil, err
				}
				state.addJoins(resolved.Joins)
				// work_item 表达式: wi.work_item_type = 'bug' AND EXISTS (... p.space_id = ?)
				// 改为 IN
				placeholders := makeQuestionMarks(len(spaceIDs))
				qa := make([]any, len(spaceIDs))
				for i, id := range spaceIDs {
					qa[i] = id
				}
				newExpr := strings.ReplaceAll(resolved.Expression, "p.space_id = ?", "p.space_id IN ("+placeholders+")")
				parts = append(parts, newExpr)
				args = append(args, qa...)

			case "schedule":
				// wi.requirement_id in (select id from requirements where ... project_id in (select id from projects where ... space_id = ?))
				resolved, err := defaultField.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: resource.Alias})
				if err != nil {
					return "", nil, err
				}
				state.addJoins(resolved.Joins)
				placeholders := makeQuestionMarks(len(spaceIDs))
				qa := make([]any, len(spaceIDs))
				for i, id := range spaceIDs {
					qa[i] = id
				}
				newExpr := strings.ReplaceAll(resolved.Expression, "space_id = ?", "space_id IN ("+placeholders+")")
				parts = append(parts, newExpr)
				args = append(args, qa...)

			case "mission":
				// missions.space_id 在主表上，默认条件是 m.space_id = ?，多空间改为 IN。
				placeholders := makeQuestionMarks(len(spaceIDs))
				qa := make([]any, len(spaceIDs))
				for i, id := range spaceIDs {
					qa[i] = id
				}
				parts = append(parts, fmt.Sprintf("m.space_id IN (%s)", placeholders))
				args = append(args, qa...)

			default:
				return "", nil, fmt.Errorf("space_id default filter not implemented for entity: %s", resource.Entity)
			}
			continue
		}

		resolved, err := defaultField.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: resource.Alias})
		if err != nil {
			return "", nil, err
		}
		state.addJoins(resolved.Joins)

		condition := strings.TrimSpace(resolved.Expression)
		if condition == "" {
			continue
		}

		parts = append(parts, condition)
		placeholderCount := strings.Count(condition, "?")
		if placeholderCount == 0 {
			continue
		}
		if placeholderCount > 1 {
			return "", nil, fmt.Errorf("default field %s has unsupported placeholder count: %d", defaultField.Key, placeholderCount)
		}

		paramValue, enabled, err := getDefaultFieldParamValue(req, defaultField.Key)
		if err != nil {
			return "", nil, err
		}
		if !enabled {
			parts = parts[:len(parts)-1]
			continue
		}
		args = append(args, paramValue)
	}
	if len(parts) == 0 {
		return "", nil, nil
	}
	return "(" + strings.Join(parts, " AND ") + ")", args, nil
}

// buildAuthBusinessScopeFilter 注入业务线权限默认条件，口径对齐：
// - requirement → GET /api/requirements 业务线范围，并 OR「我创建 / 我参与」
// - project → GET /api/projects 业务线范围，并 OR「我创建 / 我参与 / 我关注」
// - bug → GET /api/bugs（业务线 OR 我是经办人/发现人/创建人/关注人）
// - mission → 业务线范围，并 OR「我创建 / 我参与（经办人/参与人）」
//
// 边界：用户不在某业务线权限内，但创建/参与/关注了该业务线下的数据，仍应可见。
//
// 行为：
// - 未注入 ListScope → 不加权限条件
// - 已注入：业务线条件与「我相关」条件取并集；两者皆空则永假
func (l *SearchQueryLogic) buildAuthBusinessScopeFilter(entity string) (string, []any, bool, error) {
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if !hasScope {
		return "", nil, false, nil
	}

	businessIDs := scope.BusinessIDs
	userID, _ := GetUserIDFromCtx(l.ctx)
	userID = strings.TrimSpace(userID)

	switch strings.TrimSpace(entity) {
	case "requirement":
		permParts := make([]string, 0, 3)
		args := make([]any, 0, 4)

		if len(businessIDs) > 0 {
			biz := pq.Array(businessIDs)
			permParts = append(permParts, `(r.business_id = ANY(?) OR r.lead_business_id = ANY(?) OR EXISTS (
				SELECT 1 FROM requirement_business rb_auth
				WHERE rb_auth.requirement_id = r.id
					AND rb_auth.business_id = ANY(?)
			))`)
			args = append(args, biz, biz, biz)
		}
		if userID != "" {
			// 我创建 / 我参与（需求侧暂无独立「关注」表，参与人覆盖协作可见）
			permParts = append(permParts,
				`r.created_by = ?`,
				`EXISTS (
					SELECT 1 FROM requirement_participants rp_auth
					WHERE rp_auth.requirement_id = r.id
						AND rp_auth.deleted_at IS NULL
						AND rp_auth.user_id = ?
				)`,
			)
			args = append(args, userID, userID)
		}
		if len(permParts) == 0 {
			return "1 = 0", nil, true, nil
		}
		return "(" + strings.Join(permParts, " OR ") + ")", args, true, nil

	case "project":
		permParts := make([]string, 0, 4)
		args := make([]any, 0, 5)

		if len(businessIDs) > 0 {
			biz := pq.Array(businessIDs)
			permParts = append(permParts, `(p.business_id = ANY(?) OR EXISTS (
				SELECT 1 FROM project_business pb_auth
				WHERE pb_auth.project_id = p.id
					AND pb_auth.business_id = ANY(?)
			))`)
			args = append(args, biz, biz)
		}
		if userID != "" {
			permParts = append(permParts,
				`p.created_by = ?`,
				`EXISTS (
					SELECT 1 FROM project_members pm_auth_part
					WHERE pm_auth_part.project_id = p.id
						AND pm_auth_part.deleted_at IS NULL
						AND pm_auth_part.member_type IN ('PARTICIPANT', 'OWNER')
						AND pm_auth_part.user_id = ?
				)`,
				`EXISTS (
					SELECT 1 FROM project_members pm_auth_watch
					WHERE pm_auth_watch.project_id = p.id
						AND pm_auth_watch.deleted_at IS NULL
						AND pm_auth_watch.member_type = 'WATCHER'
						AND pm_auth_watch.user_id = ?
				)`,
			)
			args = append(args, userID, userID, userID)
		}
		if len(permParts) == 0 {
			return "1 = 0", nil, true, nil
		}
		return "(" + strings.Join(permParts, " OR ") + ")", args, true, nil

	case "bug":
		permParts := make([]string, 0, 5)
		args := make([]any, 0, 8)

		// 1) 业务线权限：主导 OR 协作 OR 关联需求业务线（对齐 bugs_model ANY 口径）
		if len(businessIDs) > 0 {
			biz := pq.Array(businessIDs)
			permParts = append(permParts, `(b.primary_business_id = ANY(?)
				OR EXISTS (
					SELECT 1 FROM bug_business bb_auth
					WHERE bb_auth.bug_id = b.id
						AND bb_auth.business_id = ANY(?)
				)
				OR b.requirement_id IN (
					SELECT r.id
					FROM requirements r
					LEFT JOIN requirement_business rb ON r.id = rb.requirement_id
					WHERE r.deleted_at IS NULL
						AND (r.business_id = ANY(?) OR r.lead_business_id = ANY(?) OR rb.business_id = ANY(?))
				))`)
			args = append(args, biz, biz, biz, biz, biz)
		}

		// 2) 我是经办人 / 发现人 / 创建人 / 关注人
		if userID != "" {
			permParts = append(permParts,
				`(b.assignee_user_id = ? OR b.id IN (
					SELECT bw.bug_id
					FROM bug_work_items bw
					JOIN work_items wi ON bw.work_item_id = wi.id
					WHERE wi.assignee_user_id = ?
						AND wi.deleted_at IS NULL
				))`,
				`b.discoverer_id = ?`,
				`b.created_by = ?`,
				`b.watchers @> to_jsonb(CAST(? AS text))`,
			)
			args = append(args, userID, userID, userID, userID, userID)
		}

		// 3) 未分配业务线的 Bug：同空间成员可见（PD 口径 2026-08-30）。
		// 与 bugs_model.buildWhere 的第 6 段口径严格一致——两条列表路径必须同步改，
		// 否则「同一条 Bug 在 BUG 管理列表看得到、在别处看不到」。
		// scope.SpaceIDs 来自权限中间件注入的 authorized_space_ids，已是授权后的集合。
		if len(scope.SpaceIDs) > 0 {
			permParts = append(permParts, `(COALESCE(b.primary_business_id, '') = ''
				AND NOT EXISTS (
					SELECT 1 FROM bug_business bb_unassigned
					WHERE bb_unassigned.bug_id = b.id
				)
				AND b.space_id IS NOT NULL
				AND b.space_id::text = ANY(?))`)
			args = append(args, pq.Array(scope.SpaceIDs))
		}

		if len(permParts) == 0 {
			return "1 = 0", nil, true, nil
		}
		return "(" + strings.Join(permParts, " OR ") + ")", args, true, nil

	case "mission":
		permParts := make([]string, 0, 3)
		args := make([]any, 0, 3)
		if len(businessIDs) > 0 {
			permParts = append(permParts, `EXISTS (
				SELECT 1 FROM mission_business mb_auth
				WHERE mb_auth.mission_id = m.id
					AND mb_auth.deleted_at IS NULL
					AND mb_auth.business_id = ANY(?)
			)`)
			args = append(args, pq.Array(businessIDs))
		}
		if userID != "" {
			permParts = append(permParts,
				`m.created_by = ?`,
				`EXISTS (
					SELECT 1 FROM mission_members mm_auth
					WHERE mm_auth.mission_id = m.id
						AND mm_auth.deleted_at IS NULL
						AND mm_auth.member_type IN ('OWNER', 'PARTICIPANT')
						AND mm_auth.user_id = ?
				)`,
			)
			args = append(args, userID, userID)
		}
		if len(permParts) == 0 {
			return "1 = 0", nil, true, nil
		}
		return "(" + strings.Join(permParts, " OR ") + ")", args, true, nil

	default:
		// work_item 等暂无对应 List 权限口径，不注入。
		return "", nil, false, nil
	}
}

func getDefaultFieldParamValue(req *QuerySearchRequest, fieldKey string) (any, bool, error) {
	switch strings.TrimSpace(fieldKey) {
	case "space_id":
		// space_id 已在 buildDefaultFilterSQL 中单独处理，此处不再走 = ? 路径。
		return nil, false, nil
	case "requirement_id":
		requirementID := strings.TrimSpace(req.RequirementID)
		if requirementID == "" {
			return nil, false, fmt.Errorf("requirementId is required")
		}
		return requirementID, true, nil
	default:
		return nil, false, fmt.Errorf("unsupported default field key: %s", fieldKey)
	}
}

var (
	ErrQuerySpaceRequired       = errors.New("spaceId is required")
	ErrQuerySpaceDenied         = errors.New("您没有权限查看此空间")
	ErrQueryRequirementNotFound = errors.New("requirement not found")
)

// ensureQueryEntitySpaceAccess 只收口 work_item、schedule、requirement_bug。
// 空空间对 requirement、project、bug、mission 仍是合法的跨空间查询。
func (l *SearchQueryLogic) ensureQueryEntitySpaceAccess(req *QuerySearchRequest) error {
	if req == nil {
		return nil
	}
	switch strings.TrimSpace(req.Entity) {
	case "work_item", "schedule":
		return l.ensureQuerySpacesAuthorized(mergeSpaceIDs(req.SpaceID, req.SpaceIDs))
	case "requirement_bug":
		return l.ensureRequirementBugSpaceAuthorized(req.RequirementID)
	default:
		return nil
	}
}

func (l *SearchQueryLogic) ensureQuerySpacesAuthorized(spaceIDs []string) error {
	if len(spaceIDs) == 0 {
		return ErrQuerySpaceRequired
	}
	if l.querySpaceScopeUnrestricted() {
		return nil
	}
	for _, spaceID := range spaceIDs {
		if !l.querySpaceAuthorized(spaceID) {
			return ErrQuerySpaceDenied
		}
	}
	return nil
}

func (l *SearchQueryLogic) querySpaceScopeUnrestricted() bool {
	if l == nil || l.ctx == nil {
		return true
	}
	if IsSystemAdminFromCtx(l.ctx) {
		return true
	}
	_, ok := ctxkey.GetListScope(l.ctx)
	return !ok
}

func (l *SearchQueryLogic) querySpaceAuthorized(spaceID string) bool {
	scope, ok := ctxkey.GetListScope(l.ctx)
	if !ok {
		return true
	}
	spaceID = strings.TrimSpace(spaceID)
	for _, id := range scope.SpaceIDs {
		if strings.TrimSpace(id) == spaceID {
			return true
		}
	}
	return false
}

func (l *SearchQueryLogic) ensureRequirementBugSpaceAuthorized(requirementID string) error {
	if l.querySpaceScopeUnrestricted() {
		return nil
	}
	if strings.TrimSpace(requirementID) == "" {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return ErrQueryRequirementNotFound
	}
	spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, strings.TrimSpace(requirementID))
	if err != nil {
		if model.IsNotFound(err) {
			return ErrQueryRequirementNotFound
		}
		return err
	}
	if strings.TrimSpace(spaceID) == "" {
		return ErrQueryRequirementNotFound
	}
	if !l.querySpaceAuthorized(spaceID) {
		return ErrQuerySpaceDenied
	}
	return nil
}

// mergeSpaceIDs 合并 spaceId 和 spaceIds，去重后返回。
func mergeSpaceIDs(spaceID string, spaceIDs []string) []string {
	seen := make(map[string]struct{})
	var result []string
	if s := strings.TrimSpace(spaceID); s != "" {
		seen[s] = struct{}{}
		result = append(result, s)
	}
	for _, id := range spaceIDs {
		if s := strings.TrimSpace(id); s != "" {
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				result = append(result, s)
			}
		}
	}
	return result
}

func mergeWhereClause(baseSQL string, baseArgs []any, extraSQL string, extraArgs []any) (string, []any) {
	if strings.TrimSpace(baseSQL) == "" {
		return extraSQL, extraArgs
	}
	if strings.TrimSpace(extraSQL) == "" {
		return baseSQL, baseArgs
	}

	mergedSQL := "(" + baseSQL + " AND " + extraSQL + ")"
	mergedArgs := make([]any, 0, len(baseArgs)+len(extraArgs))
	mergedArgs = append(mergedArgs, baseArgs...)
	mergedArgs = append(mergedArgs, extraArgs...)
	return mergedSQL, mergedArgs
}

func renderExecutableSQL(sql string, vars []any) string {
	if len(vars) == 0 || !strings.Contains(sql, "?") {
		return sql
	}

	var b strings.Builder
	argIdx := 0
	for _, ch := range sql {
		if ch == '?' && argIdx < len(vars) {
			b.WriteString(toSQLLiteral(vars[argIdx]))
			argIdx++
			continue
		}
		b.WriteRune(ch)
	}
	return b.String()
}

func toSQLLiteral(v any) string {
	if v == nil {
		return "NULL"
	}

	switch val := v.(type) {
	case string:
		return "'" + strings.ReplaceAll(val, "'", "''") + "'"
	case []byte:
		return "'" + strings.ReplaceAll(string(val), "'", "''") + "'"
	case time.Time:
		return "'" + val.Format("2006-01-02 15:04:05.999999999") + "'"
	case bool:
		if val {
			return "TRUE"
		}
		return "FALSE"
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprintf("%v", v)
	default:
		return "'" + strings.ReplaceAll(fmt.Sprintf("%v", v), "'", "''") + "'"
	}
}

// buildCurrentVisibleNodeStatusCondition 处理 current_visible_node 筛选。
// 支持两类值的混合过滤：
//   - 需求整体状态枚举（completed/terminated/in_progress）→ 使用 status 字段的 CASE 表达式
//   - 模板节点状态文本（如"PRD精化中"）→ 使用 CurrentVisibleNodeResolver 表达式
//     （终态需求已映射为 completed/terminated，不会再命中残留模板 status_text）
//
// 与 /query/groups 分组口径一致：groups 直接 GROUP BY 同一 resolver Expression。
func buildCurrentVisibleNodeStatusCondition(opType operator.OperatorType, value any, state *queryBuildState) (string, []any, bool) {
	opImpl, ok := operator.GetOperator(opType)
	if !ok {
		return "", nil, false
	}

	value = requirementstatus.NormalizeValue(value)
	statusValues := extractStatusValues(value)
	templateValues := extractTemplateValues(value)

	// 构建 status 枚举条件
	var statusCondition string
	var statusArgs []any
	if len(statusValues) > 0 {
		cond, args, err := opImpl.Build(statusCaseCol, adaptValue(statusValues, value))
		if err != nil {
			return "", nil, false
		}
		statusCondition = cond
		statusArgs = args
	}

	// 构建模板状态文本条件（Expression 已把 DONE/TERMINATED 映射走，无需再 AND 排除终态）。
	var templateCondition string
	var templateArgs []any
	if len(templateValues) > 0 {
		resolved, err := queryrequirement.CurrentVisibleNodeResolver{}.Resolve(queryengine.ResolveContext{ResourceAlias: state.resource.Alias})
		if err != nil {
			return "", nil, len(statusValues) > 0
		}
		state.addJoins(resolved.Joins)
		opCond, opArgs, err := opImpl.Build(resolved.Expression, adaptValue(templateValues, value))
		if err != nil {
			return "", nil, len(statusValues) > 0
		}
		switch opType {
		case operator.OpAllNotIn, operator.OpNotEquals:
			// 兼容旧数据：若 Expression 未覆盖到的边界场景，仍把未点名的终态枚举加回。
			remainingTerminal := remainingTerminalStatusEnums(statusValues)
			if len(remainingTerminal) > 0 {
				templateCondition = fmt.Sprintf("(%s OR %s IN %s)", opCond, statusCaseCol, statusEnumList(remainingTerminal))
			} else {
				templateCondition = opCond
			}
		default:
			templateCondition = opCond
		}
		templateArgs = opArgs
	}

	// 合并：in/equals 用 OR（匹配任一），all_not_in/not_equals 用 AND（同时排除）
	var joinLogic string
	switch opType {
	case operator.OpIn, operator.OpEquals:
		joinLogic = "OR"
	default:
		joinLogic = "AND"
	}

	if statusCondition != "" && templateCondition != "" {
		return fmt.Sprintf("(%s %s %s)", statusCondition, joinLogic, templateCondition), append(statusArgs, templateArgs...), true
	}
	if statusCondition != "" {
		return statusCondition, statusArgs, true
	}
	if templateCondition != "" {
		return templateCondition, templateArgs, true
	}
	// 无有效值
	return "", nil, false
}

// remainingTerminalStatusEnums 返回不在排除列表中的终态枚举值（completed/terminated）。
// in_progress 不进行加回，因为进行中的需求状态由模板节点决定。
func remainingTerminalStatusEnums(excluded []string) []string {
	excludeSet := make(map[string]struct{}, len(excluded))
	for _, v := range excluded {
		excludeSet[v] = struct{}{}
	}
	terminalValues := []string{"completed", "terminated", "suspended"}
	var result []string
	for _, v := range terminalValues {
		if _, ok := excludeSet[v]; !ok {
			result = append(result, v)
		}
	}
	return result
}

// statusEnumList 拼接状态枚举值的 SQL IN 列表，如 "('in_progress','terminated')"。
func statusEnumList(values []string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, "'"+v+"'")
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

const statusCaseCol = "(CASE WHEN r.status = 'DONE' THEN 'completed' WHEN r.status = 'TERMINATED' THEN 'terminated' WHEN r.status = 'SUSPENDED' THEN 'suspended' ELSE 'in_progress' END)"

// extractStatusValues 从过滤值中提取属于 RequirementStatusOptions 的值。
func extractStatusValues(value any) []string {
	statusSet := make(map[string]struct{}, len(enums.RequirementStatusOptions))
	for _, opt := range enums.RequirementStatusOptions {
		statusSet[opt.Value] = struct{}{}
	}

	var result []string
	collect := func(s string) {
		if _, ok := statusSet[s]; ok {
			result = append(result, s)
		}
	}
	switch v := value.(type) {
	case string:
		collect(v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				collect(s)
			}
		}
	case []string:
		for _, s := range v {
			collect(s)
		}
	}
	return result
}

// extractTemplateValues 从过滤值中提取不属于 RequirementStatusOptions 的模板状态文本值。
func extractTemplateValues(value any) []string {
	statusSet := make(map[string]struct{}, len(enums.RequirementStatusOptions))
	for _, opt := range enums.RequirementStatusOptions {
		statusSet[opt.Value] = struct{}{}
	}

	var result []string
	collect := func(s string) {
		if _, ok := statusSet[s]; !ok && s != "" {
			result = append(result, s)
		}
	}
	switch v := value.(type) {
	case string:
		collect(v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				collect(s)
			}
		}
	case []string:
		for _, s := range v {
			collect(s)
		}
	}
	return result
}

// adaptValue 将过滤后的 statusValues 适配为与原 value 相同类型。
func adaptValue(statusValues []string, originalValue any) any {
	switch originalValue.(type) {
	case []any:
		result := make([]any, len(statusValues))
		for i, s := range statusValues {
			result[i] = s
		}
		return result
	case []string:
		return statusValues
	default:
		if len(statusValues) == 1 {
			return statusValues[0]
		}
		return statusValues
	}
}

// expandAssigneeGroupFilter 将 filter 树中的 assignee_group 节点展开为 assignee_user 节点。
// 对每个 assignee_group/in 节点，查询群组成员并将结果替换为 assignee_user/in 节点。
func (l *SearchQueryLogic) expandAssigneeGroupFilter(node *QueryFilterNode, spaceID string) error {
	if node == nil {
		return nil
	}
	if len(node.Children) > 0 {
		for i := range node.Children {
			if err := l.expandAssigneeGroupFilter(&node.Children[i], spaceID); err != nil {
				return err
			}
		}
		return nil
	}

	// 叶子节点：检查是否为 assignee_group/in
	if node.Field != "assignee_group" || node.Operator != "in" {
		return nil
	}

	groupIDs, err := toStringSlice(node.Value)
	if err != nil || len(groupIDs) == 0 {
		return nil
	}

	// 查询所有群组的成员 ID（去重）
	userIDs, err := l.expandGroupIDsToUserIDs(groupIDs)
	if err != nil {
		return fmt.Errorf("expand assignee_group to user IDs: %w", err)
	}
	if len(userIDs) == 0 {
		// 群组无成员：替换为空条件，使查询返回空结果
		node.Field = "assignee_user"
		node.Operator = "in"
		node.Value = []string{"__empty__"}
		return nil
	}

	// 替换为 assignee_user/in
	node.Field = "assignee_user"
	node.Value = userIDs
	return nil
}

// expandGroupIDsToUserIDs 将群组 ID 列表展开为去重的用户 ID 列表。
func (l *SearchQueryLogic) expandGroupIDsToUserIDs(groupIDs []string) ([]string, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	var userIDs []string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("user_group_members").
		Select("DISTINCT user_id").
		Where("user_group_id IN ? AND deleted_at IS NULL", groupIDs).
		Pluck("user_id", &userIDs).Error; err != nil {
		return nil, err
	}
	return userIDs, nil
}

func toStringSlice(v any) ([]string, error) {
	if v == nil {
		return nil, nil
	}
	if arr, ok := v.([]any); ok {
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out, nil
	}
	if arr, ok := v.([]string); ok {
		return arr, nil
	}
	return nil, fmt.Errorf("cannot convert to []string: %T", v)
}

// extractAssigneeUserIDs 从 filter 树中提取 assignee_user/in 的用户 ID 列表（去重）。
func extractAssigneeUserIDs(node *QueryFilterNode) []string {
	if node == nil {
		return nil
	}
	userIDSet := make(map[string]struct{})
	collectAssigneeUserIDs(node, userIDSet)
	if len(userIDSet) == 0 {
		return nil
	}
	userIDs := make([]string, 0, len(userIDSet))
	for uid := range userIDSet {
		userIDs = append(userIDs, uid)
	}
	return userIDs
}

func collectAssigneeUserIDs(node *QueryFilterNode, set map[string]struct{}) {
	if node == nil {
		return
	}
	if len(node.Children) > 0 {
		for i := range node.Children {
			collectAssigneeUserIDs(&node.Children[i], set)
		}
		return
	}
	if node.Field == "assignee_user" && node.Operator == "in" {
		if ids, err := toStringSlice(node.Value); err == nil {
			for _, id := range ids {
				id = strings.TrimSpace(id)
				if id != "" && id != "__empty__" {
					set[id] = struct{}{}
				}
			}
		}
	}
}

// ===================================================================
// ScheduleDataAggregator: 按人聚合排期数据
// ===================================================================

// schedulePerson 聚合响应中的人员行。
type schedulePerson struct {
	UserID             string                      `json:"userId"`
	Username           string                      `json:"username"`
	UserKey            string                      `json:"userKey"`
	AvatarURL          string                      `json:"avatarUrl,omitempty"`
	Department         string                      `json:"department,omitempty"`
	ScheduledCount     int                         `json:"scheduledCount"`
	UnscheduledCount   int                         `json:"unscheduledCount"`
	OpenBugCount       int                         `json:"openBugCount"`
	Demands            []scheduleDemand            `json:"demands"`
	UnscheduledDemands []scheduleUnscheduledDemand `json:"unscheduledDemands"`
	Bugs               []scheduleBug               `json:"bugs"`
	Missions           []scheduleMission           `json:"missions"`
}

type scheduleUnscheduledDemand struct {
	RequirementID     string         `json:"requirementId"`
	Title             string         `json:"title"`
	Status            string         `json:"status"`
	Phase             string         `json:"phase"`
	StatusText        string         `json:"statusText"`
	TotalEstimateDays *float64       `json:"totalEstimateDays,omitempty"`
	Tasks             []scheduleTask `json:"tasks"`
	CanView           bool           `json:"canView"`
}

type scheduleUnscheduledTask struct {
	WorkItemID    string
	RequirementID string
	Title         string
	Node          string
	Status        string
	PlannedStart  string
	PlannedEnd    string
	EstimateDays  *float64
}

type scheduleDemand struct {
	RequirementID     string         `json:"requirementId"`
	Title             string         `json:"title"`
	Status            string         `json:"status"`
	Phase             string         `json:"phase"`
	PlannedStart      string         `json:"plannedStart"`
	PlannedEnd        string         `json:"plannedEnd"`
	TotalEstimateDays *float64       `json:"totalEstimateDays,omitempty"`
	Tasks             []scheduleTask `json:"tasks"`
	CanView           bool           `json:"canView"`
}

type scheduleTask struct {
	WorkItemID   string   `json:"workItemId"`
	Title        string   `json:"title"`
	Node         string   `json:"node,omitempty"`
	PlannedStart string   `json:"plannedStart"`
	PlannedEnd   string   `json:"plannedEnd"`
	Status       string   `json:"status"`
	EstimateDays *float64 `json:"estimateDays,omitempty"`
}

type scheduleBug struct {
	BugID             string `json:"bugId"`
	BugNo             string `json:"bugNo"`
	Title             string `json:"title"`
	Status            string `json:"status"`
	ReporterName      string `json:"reporterName"`
	ReporterAvatarURL string `json:"reporterAvatarUrl,omitempty"`
}

type scheduleMission struct {
	MissionID    string `json:"missionId"`
	MissionNo    string `json:"missionNo"`
	Title        string `json:"title"`
	Priority     string `json:"priority"`
	Status       string `json:"status"`
	PlannedStart string `json:"plannedStart"`
	PlannedEnd   string `json:"plannedEnd"`
	OwnerUserID  string `json:"-"`
}

// aggregateScheduleData 将 search 返回的 work_items 行按人员聚合。
// rows 已经是 query engine 过滤后的 work_items 结果。
// filterUserIDs 是 filter 中指定的用户 ID 列表，用于保证即使没有匹配的工作项也返回这些人员。
// spaceIDs 用于未排期和任务查询的空间隔离，与 schedule 默认 filter 一致。
func (l *SearchQueryLogic) aggregateScheduleData(rows []map[string]interface{}, filter QueryFilterNode, filterUserIDs []string, spaceIDs []string) ([]map[string]interface{}, error) {
	// Step 1: 区分两类用户
	rowUserIDSet := make(map[string]struct{})
	for _, row := range rows {
		if uid, ok := row["assignee_user_id"]; ok && uid != nil {
			s := fmt.Sprintf("%v", uid)
			s = strings.TrimSpace(s)
			if s != "" && s != "<nil>" {
				rowUserIDSet[s] = struct{}{}
			}
		}
	}
	allUserIDSet := make(map[string]struct{})
	for uid := range rowUserIDSet {
		allUserIDSet[uid] = struct{}{}
	}
	for _, uid := range filterUserIDs {
		uid = strings.TrimSpace(uid)
		if uid != "" && uid != "__empty__" {
			allUserIDSet[uid] = struct{}{}
		}
	}

	primarySpaceID := ""
	if len(spaceIDs) > 0 {
		primarySpaceID = spaceIDs[0]
	}
	scheduledMissions, unscheduledMissions, err := l.batchGetScheduleMissions(primarySpaceID, filter, filterUserIDs)
	if err != nil {
		return nil, err
	}
	for _, mission := range scheduledMissions {
		if uid := strings.TrimSpace(mission.OwnerUserID); uid != "" {
			allUserIDSet[uid] = struct{}{}
		}
	}

	if len(allUserIDSet) == 0 {
		return []map[string]interface{}{{"people": []schedulePerson{}}}, nil
	}
	rowUserIDs := make([]string, 0, len(rowUserIDSet))
	for uid := range rowUserIDSet {
		rowUserIDs = append(rowUserIDs, uid)
	}
	allUserIDs := make([]string, 0, len(allUserIDSet))
	for uid := range allUserIDSet {
		allUserIDs = append(allUserIDs, uid)
	}

	// Step 2: 从 filter 中提取 task_scope
	taskScopes := extractTaskScopeFromFilter(&filter)

	// Step 3: 按人聚合 work_items（CPU 计算）
	personTasks := make(map[string][]scheduleTask)
	schedTaskReqMap := make(map[string]string)
	schedReqIDSet := make(map[string]struct{})

	for _, row := range rows {
		assigneeID := strings.TrimSpace(fmt.Sprintf("%v", row["assignee_user_id"]))
		if assigneeID == "" || assigneeID == "<nil>" {
			continue
		}

		wiID := strings.TrimSpace(fmt.Sprintf("%v", row["id"]))
		status := strings.TrimSpace(fmt.Sprintf("%v", row["status"]))

		if taskScopes != nil && len(taskScopes.values) > 0 {
			inSet := false
			for _, scope := range taskScopes.values {
				if scope == "all" || status == scope {
					inSet = true
					break
				}
			}
			if taskScopes.negated {
				if inSet {
					continue
				}
			} else {
				if !inSet {
					continue
				}
			}
		}

		title := strings.TrimSpace(fmt.Sprintf("%v", row["title"]))
		plannedStart := formatDateVal(row["planned_start_at"])
		plannedEnd := formatDateVal(row["planned_end_at"])

		task := scheduleTask{
			WorkItemID:   wiID,
			Title:        title,
			PlannedStart: plannedStart,
			PlannedEnd:   plannedEnd,
			Status:       status,
			EstimateDays: parseScheduleEstimateDaysVal(row["estimate_days"]),
		}
		personTasks[assigneeID] = append(personTasks[assigneeID], task)

		if reqID, ok := row["requirement_id"]; ok && reqID != nil {
			s := strings.TrimSpace(fmt.Sprintf("%v", reqID))
			if s != "" && s != "<nil>" {
				schedTaskReqMap[wiID] = s
				schedReqIDSet[s] = struct{}{}
			}
		}
	}

	// Step 4: 查询需求信息
	reqIDs := make([]string, 0, len(schedReqIDSet))
	for id := range schedReqIDSet {
		reqIDs = append(reqIDs, id)
	}
	reqMap, err := l.batchGetRequirements(reqIDs)
	if err != nil {
		return nil, fmt.Errorf("batch get requirements: %w", err)
	}

	// Step 4b: 查询需求关联的所有 work_items（不限 assignee），用于计算需求的时间范围
	reqDateRange, err := l.batchGetRequirementDateRanges(reqIDs)
	if err != nil {
		return nil, fmt.Errorf("batch get requirement date ranges: %w", err)
	}

	// Step 5: 构建 demands（CPU 计算）+ 聚合需求日期
	personDemands := make(map[string][]scheduleDemand)
	for _, uid := range rowUserIDs {
		demandMap := make(map[string]*scheduleDemand)

		for _, task := range personTasks[uid] {
			reqID := schedTaskReqMap[task.WorkItemID]
			if reqID == "" {
				continue
			}
			if _, ok := demandMap[reqID]; !ok {
				req := reqMap[reqID]
				demandMap[reqID] = &scheduleDemand{
					RequirementID: reqID,
					Title:         req.title,
					Status:        req.status,
					Phase:         req.phase,
				}
			}
			demandMap[reqID].Tasks = append(demandMap[reqID].Tasks, task)
		}

		// 使用跨用户的需求日期范围（所有 work_items 的最小开始～最大结束）
		for _, d := range demandMap {
			if dr, ok := reqDateRange[d.RequirementID]; ok {
				d.PlannedStart = dr.minStart
				d.PlannedEnd = dr.maxEnd
			}
			d.TotalEstimateDays = sumScheduleTaskEstimateDays(d.Tasks)
			personDemands[uid] = append(personDemands[uid], *d)
		}
	}

	// Step 6: 并发查询 users 和 bugs
	type usersResult struct {
		users map[string]userInfo
		err   error
	}
	type bugsResult struct {
		bugs map[string][]scheduleBug
		err  error
	}

	usersCh := make(chan usersResult, 1)
	bugsCh := make(chan bugsResult, 1)

	go func() {
		users, err := l.batchGetUsers(allUserIDs)
		usersCh <- usersResult{users, err}
	}()

	go func() {
		bugs, err := l.batchGetBugsByUserIDs(rowUserIDs)
		bugsCh <- bugsResult{bugs, err}
	}()

	usersRes := <-usersCh
	if usersRes.err != nil {
		return nil, fmt.Errorf("batch get users: %w", usersRes.err)
	}
	users := usersRes.users

	bugsRes := <-bugsCh
	if bugsRes.err != nil {
		return nil, fmt.Errorf("batch get bugs: %w", bugsRes.err)
	}
	personBugs := bugsRes.bugs

	// Step 7: 查询未排期 work_items。
	// 主列表 rows 受 planned_end_at 区间交叉过滤，全未排期的需求不会进入 rows；
	// 未排期口径改为：需求 created_at 落在资源日历日期范围内，且该人员名下存在 planned_end_at 为空的任务。
	calendarRange := extractPlannedDateRangeFromFilter(&filter)
	personUnscheduled, err := l.batchGetUnscheduledWorkItems(allUserIDs, calendarRange, spaceIDs, taskScopes)
	if err != nil {
		return nil, fmt.Errorf("batch get unscheduled work items: %w", err)
	}
	unschedReqIDSet := make(map[string]struct{})
	for _, tasks := range personUnscheduled {
		for _, task := range tasks {
			reqID := strings.TrimSpace(task.RequirementID)
			if reqID != "" {
				unschedReqIDSet[reqID] = struct{}{}
			}
		}
	}
	missingUnschedReqIDs := make([]string, 0)
	for reqID := range unschedReqIDSet {
		if _, ok := reqMap[reqID]; !ok {
			missingUnschedReqIDs = append(missingUnschedReqIDs, reqID)
		}
	}
	if len(missingUnschedReqIDs) > 0 {
		extraReqMap, err := l.batchGetRequirements(missingUnschedReqIDs)
		if err != nil {
			return nil, fmt.Errorf("batch get unscheduled requirements: %w", err)
		}
		for reqID, info := range extraReqMap {
			reqMap[reqID] = info
		}
	}

	personUnscheduledDemands := buildPersonUnscheduledDemands(personUnscheduled, reqMap)

	// Step 8: 收集所有需求 ID，查询当前登录人通过 requirements 查询引擎可见的需求集合。
	allReqIDSet := make(map[string]struct{})
	for _, demands := range personDemands {
		for _, d := range demands {
			allReqIDSet[d.RequirementID] = struct{}{}
		}
	}
	for _, demands := range personUnscheduledDemands {
		for _, d := range demands {
			allReqIDSet[d.RequirementID] = struct{}{}
		}
	}
	allReqIDs := make([]string, 0, len(allReqIDSet))
	for id := range allReqIDSet {
		allReqIDs = append(allReqIDs, id)
	}
	visibleReqIDs, err := l.batchGetVisibleRequirementIDs(allReqIDs)
	if err != nil {
		return nil, fmt.Errorf("batch get visible requirement IDs: %w", err)
	}
	visibleSet := make(map[string]struct{}, len(visibleReqIDs))
	for _, id := range visibleReqIDs {
		visibleSet[id] = struct{}{}
	}

	// Step 9: 构建最终 person 列表，对无权限的需求遮罩 title 并标记 canView。
	people := make([]schedulePerson, 0, len(allUserIDs))
	for _, uid := range allUserIDs {
		u := users[uid]
		demands := personDemands[uid]
		unscheduledDemands := personUnscheduledDemands[uid]
		bugs := personBugs[uid]

		scheduled := 0
		for i := range demands {
			scheduled += len(demands[i].Tasks)
			if _, ok := visibleSet[demands[i].RequirementID]; !ok {
				demands[i].Title = "****"
				demands[i].CanView = false
			} else {
				demands[i].CanView = true
			}
		}
		for i := range unscheduledDemands {
			if _, ok := visibleSet[unscheduledDemands[i].RequirementID]; !ok {
				unscheduledDemands[i].Title = "****"
				unscheduledDemands[i].CanView = false
			} else {
				unscheduledDemands[i].CanView = true
			}
		}

		// 排序：demands 按 requirementId，bugs 按 bugId
		sortDemands(demands)
		sortUnscheduledDemands(unscheduledDemands)
		sortBugs(bugs)

		people = append(people, schedulePerson{
			UserID:             uid,
			Username:           u.username,
			UserKey:            u.userKey,
			AvatarURL:          u.avatarURL,
			Department:         u.department,
			ScheduledCount:     scheduled,
			UnscheduledCount:   countUnscheduledDemands(unscheduledDemands),
			OpenBugCount:       len(bugs),
			Demands:            demands,
			UnscheduledDemands: unscheduledDemands,
			Bugs:               bugs,
			Missions:           []scheduleMission{},
		})
	}

	people = attachScheduleMissions(people, scheduledMissions, unscheduledMissions)
	for i := range people {
		if strings.TrimSpace(people[i].Username) != "" {
			continue
		}
		u := users[people[i].UserID]
		people[i].Username = u.username
		people[i].UserKey = u.userKey
		people[i].AvatarURL = u.avatarURL
		people[i].Department = u.department
	}

	// 按 username 排序，保证返回顺序稳定
	sort.SliceStable(people, func(i, j int) bool {
		if people[i].Username == people[j].Username {
			return people[i].UserID < people[j].UserID
		}
		return people[i].Username < people[j].Username
	})

	return []map[string]interface{}{{"people": people}}, nil
}

// dateRange 需求下所有 work_items 的日期范围。
type dateRange struct {
	minStart string
	maxEnd   string
}

// batchGetRequirementDateRanges 查询每个需求下所有 work_items 的日期范围（不限 assignee）。
func (l *SearchQueryLogic) batchGetRequirementDateRanges(reqIDs []string) (map[string]dateRange, error) {
	if len(reqIDs) == 0 {
		return map[string]dateRange{}, nil
	}

	type drRow struct {
		RequirementID string  `gorm:"column:requirement_id"`
		MinStart      *string `gorm:"column:min_start"`
		MaxEnd        *string `gorm:"column:max_end"`
	}

	var rows []drRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("work_items").
		Select("requirement_id, MIN(planned_start_at) as min_start, MAX(planned_end_at) as max_end").
		Where("requirement_id IN ? AND deleted_at IS NULL", reqIDs).
		Group("requirement_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[string]dateRange, len(rows))
	for _, r := range rows {
		dr := dateRange{}
		if r.MinStart != nil {
			dr.minStart = formatDateStr(*r.MinStart)
		}
		if r.MaxEnd != nil {
			dr.maxEnd = formatDateStr(*r.MaxEnd)
		}
		result[r.RequirementID] = dr
	}
	return result, nil
}

// formatDateStr 将日期字符串格式化为 YYYY-MM-DD。
func formatDateStr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("2006-01-02")
	}
	return s
}

// requirementInfo 简化的需求信息。
type requirementInfo struct {
	title  string
	status string
	phase  string
}

// batchGetRequirements 批量查询需求信息。
func (l *SearchQueryLogic) batchGetRequirements(ids []string) (map[string]requirementInfo, error) {
	if len(ids) == 0 {
		return map[string]requirementInfo{}, nil
	}

	type reqRow struct {
		ID     string         `gorm:"column:id"`
		Title  string         `gorm:"column:title"`
		Status string         `gorm:"column:status"`
		Phase  sql.NullString `gorm:"column:phase"`
	}

	// phase 是需求当前停留节点的展示名（「UI 设计」「需求开发」这类，来自模板节点的 status_text）。
	// 关联路径与 CurrentVisibleNodeResolver 保持一致：requirement_phases 与
	// requirement_template_phases 是两张独立表、ID 不通用，必须靠 phase_code + template_id 搭桥。
	var rows []reqRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirements AS r").
		Select("r.id, r.title, r.status, rtn_visible.status_text AS phase").
		Joins("LEFT JOIN requirement_nodes rn_visible ON rn_visible.id = r.current_visible_node_id::uuid AND rn_visible.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_phases rp_visible ON rp_visible.id = rn_visible.requirement_phase_id AND rp_visible.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_template_phases rtp_visible ON rtp_visible.template_id = r.template_id AND rtp_visible.deleted_at IS NULL AND rtp_visible.phase_code = rp_visible.phase_code").
		Joins("LEFT JOIN requirement_template_nodes rtn_visible ON rtn_visible.template_phase_id = rtp_visible.id AND rtn_visible.deleted_at IS NULL AND rtn_visible.node_code = rn_visible.node_code").
		Where("r.id IN ? AND r.deleted_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[string]requirementInfo, len(rows))
	for _, r := range rows {
		result[r.ID] = requirementInfo{
			title:  r.Title,
			status: r.Status,
			phase:  requirementstatus.Normalize(strings.TrimSpace(r.Phase.String)),
		}
	}
	return result, nil
}

// batchGetUsers 批量查询用户信息。
func (l *SearchQueryLogic) batchGetUsers(ids []string) (map[string]userInfo, error) {
	if len(ids) == 0 {
		return map[string]userInfo{}, nil
	}
	type userRow struct {
		ID         string `gorm:"column:id"`
		UserKey    string `gorm:"column:user_key"`
		Username   string `gorm:"column:username"`
		AvatarURL  string `gorm:"column:avatar_url"`
		Department string `gorm:"column:department"`
	}
	var rows []userRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("users").
		Where("id IN ? AND deleted_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]userInfo, len(rows))
	for _, r := range rows {
		result[r.ID] = userInfo{
			userKey:    r.UserKey,
			username:   r.Username,
			avatarURL:  r.AvatarURL,
			department: r.Department,
		}
	}
	return result, nil
}

type userInfo struct {
	userKey    string
	username   string
	avatarURL  string
	department string
}

// batchGetBugsByUserIDs 批量查询指定用户的未完成 Bug。
func (l *SearchQueryLogic) batchGetBugsByUserIDs(userIDs []string) (map[string][]scheduleBug, error) {
	if len(userIDs) == 0 {
		return map[string][]scheduleBug{}, nil
	}

	type bugRow struct {
		AssigneeUserID    string `gorm:"column:assignee_user_id"`
		BugID             string `gorm:"column:bug_id"`
		Title             string `gorm:"column:title"`
		Status            string `gorm:"column:status"`
		ReporterName      string `gorm:"column:reporter_name"`
		ReporterAvatarURL string `gorm:"column:reporter_avatar_url"`
	}

	// 通过 bug_work_items 关联 bugs，按 assignee_user_id 过滤
	var rows []bugRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("bug_work_items bwi").
		Select("b.assignee_user_id, b.id as bug_id, b.title, b.status, u.username as reporter_name, COALESCE(u.avatar_url, '') as reporter_avatar_url").
		Joins("JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
		Joins("LEFT JOIN users u ON u.id = b.discoverer_id AND u.deleted_at IS NULL").
		Where("bwi.work_item_id IS NOT NULL AND b.assignee_user_id IN ? AND b.status NOT IN ('closed', 'suspended')", userIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[string][]scheduleBug)
	seen := make(map[string]bool)
	for _, r := range rows {
		uid := strings.TrimSpace(r.AssigneeUserID)
		if uid == "" {
			continue
		}
		// bug_work_items 是多对多关联表，同一 bug 关联多个 work_item 时会返回多行，需去重
		seenKey := uid + ":" + r.BugID
		if seen[seenKey] {
			continue
		}
		seen[seenKey] = true
		result[uid] = append(result[uid], scheduleBug{
			BugID:             r.BugID,
			BugNo:             r.BugID,
			Title:             r.Title,
			Status:            r.Status,
			ReporterName:      r.ReporterName,
			ReporterAvatarURL: r.ReporterAvatarURL,
		})
	}
	return result, nil
}

// taskScopeFilter 提取的 task_scope 过滤条件。
type taskScopeFilter struct {
	values  []string // 状态值集合
	negated bool     // true=all_not_in（排除），false=in/equals（包含）
}

// extractTaskScopeFromFilter 从 filter 树中提取 task_scope 值集合及操作符类型。
func extractTaskScopeFromFilter(node *QueryFilterNode) *taskScopeFilter {
	if node == nil {
		return nil
	}
	if node.Field == "task_scope" {
		if node.Operator == "equals" {
			if s, ok := node.Value.(string); ok {
				s = strings.TrimSpace(s)
				if s != "" {
					return &taskScopeFilter{values: []string{s}, negated: false}
				}
			}
		} else if node.Operator == "in" || node.Operator == "all_not_in" {
			if ids, err := toStringSlice(node.Value); err == nil {
				var result []string
				for _, id := range ids {
					id = strings.TrimSpace(id)
					if id != "" {
						result = append(result, id)
					}
				}
				if len(result) > 0 {
					return &taskScopeFilter{values: result, negated: node.Operator == "all_not_in"}
				}
			}
		}
	}
	for i := range node.Children {
		if v := extractTaskScopeFromFilter(&node.Children[i]); v != nil {
			return v
		}
	}
	return nil
}

// calendarDateRange 资源日历看板的日期区间（YYYY-MM-DD）。
type calendarDateRange struct {
	start string
	end   string
}

// extractPlannedDateRangeFromFilter 从 filter 树中提取 planned_end_at 的 date_range_overlap 区间。
func extractPlannedDateRangeFromFilter(node *QueryFilterNode) *calendarDateRange {
	if node == nil {
		return nil
	}
	if node.Field == "planned_end_at" && node.Operator == "date_range_overlap" {
		if values, err := toStringSlice(node.Value); err == nil && len(values) == 2 {
			start := formatDateStr(values[0])
			end := formatDateStr(values[1])
			if start != "" && end != "" {
				return &calendarDateRange{start: start, end: end}
			}
		}
	}
	for i := range node.Children {
		if r := extractPlannedDateRangeFromFilter(&node.Children[i]); r != nil {
			return r
		}
	}
	return nil
}

func workItemMatchesTaskScope(status string, taskScopes *taskScopeFilter) bool {
	if taskScopes == nil || len(taskScopes.values) == 0 {
		return true
	}
	status = strings.TrimSpace(status)
	inSet := false
	for _, scope := range taskScopes.values {
		if scope == "all" || status == scope {
			inSet = true
			break
		}
	}
	if taskScopes.negated {
		return !inSet
	}
	return inSet
}

// isExcludedUnscheduledRequirementStatus 已终止/已完成需求不参与未排期统计。
func isExcludedUnscheduledRequirementStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "TERMINATED", "DONE", "COMPLETED":
		return true
	default:
		return false
	}
}

// unscheduledRequirementScopeSQL 未排期需求纳入范围：created_at 落在日历内，或该人员名下存在已排期且已完成、
// 且排期与日历区间交叉的任务（用于老需求仍有待排期节点的场景）。
func unscheduledRequirementScopeSQL() string {
	return `(
		(r.created_at >= ? AND r.created_at < ?)
		OR EXISTS (
			SELECT 1 FROM work_items wi_done
			WHERE wi_done.requirement_id = wi.requirement_id
			  AND wi_done.assignee_user_id = wi.assignee_user_id
			  AND wi_done.deleted_at IS NULL
			  AND LOWER(TRIM(COALESCE(wi_done.work_item_type, ''))) <> 'review'
			  AND wi_done.planned_end_at IS NOT NULL
			  AND LOWER(TRIM(wi_done.status)) = 'completed'
			  AND wi_done.planned_start_at < ?
			  AND wi_done.planned_end_at >= ?
		)
	)`
}

func isCompletedScheduledWorkItem(status string, plannedEnd *string) bool {
	if plannedEnd == nil || strings.TrimSpace(*plannedEnd) == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(status), "completed")
}

func countUnscheduledDemands(demands []scheduleUnscheduledDemand) int {
	return len(demands)
}

// batchGetUnscheduledWorkItems 查询指定人员在资源日历范围内的未排期 work_items；
// 同一需求下已排期且已完成的任务一并返回，供弹窗展示详情。
func (l *SearchQueryLogic) batchGetUnscheduledWorkItems(
	userIDs []string,
	calendarRange *calendarDateRange,
	spaceIDs []string,
	taskScopes *taskScopeFilter,
) (map[string][]scheduleUnscheduledTask, error) {
	if len(userIDs) == 0 || calendarRange == nil {
		return map[string][]scheduleUnscheduledTask{}, nil
	}

	endExclusive, err := time.Parse("2006-01-02", calendarRange.end)
	if err != nil {
		return nil, fmt.Errorf("invalid calendar end date %q: %w", calendarRange.end, err)
	}
	endBound := endExclusive.AddDate(0, 0, 1).Format("2006-01-02")

	type wiRow struct {
		AssigneeUserID string  `gorm:"column:assignee_user_id"`
		ID             string  `gorm:"column:id"`
		Title          string  `gorm:"column:title"`
		Status         string  `gorm:"column:status"`
		RequirementID  string  `gorm:"column:requirement_id"`
		Node           *string `gorm:"column:node"`
		PlannedStartAt *string `gorm:"column:planned_start_at"`
		PlannedEndAt   *string `gorm:"column:planned_end_at"`
		EstimateDays   *string `gorm:"column:estimate_days"`
	}

	var rows []wiRow
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("work_items wi").
		Select(`wi.assignee_user_id, wi.id, wi.title, wi.status, wi.requirement_id, wi.planned_start_at, wi.planned_end_at, wi.estimate_days,
			COALESCE(NULLIF(TRIM(rtn_task.status_text), ''), NULLIF(TRIM(rn_task.title), '')) AS node`).
		Joins("JOIN requirements r ON r.id = wi.requirement_id AND r.deleted_at IS NULL").
		Joins("JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_nodes rn_task ON rn_task.id = wi.requirement_node_id AND rn_task.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_phases rp_task ON rp_task.id = rn_task.requirement_phase_id AND rp_task.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_template_phases rtp_task ON rtp_task.template_id = r.template_id AND rtp_task.deleted_at IS NULL AND rtp_task.phase_code = rp_task.phase_code").
		Joins("LEFT JOIN requirement_template_nodes rtn_task ON rtn_task.template_phase_id = rtp_task.id AND rtn_task.deleted_at IS NULL AND rtn_task.node_code = rn_task.node_code").
		Where("UPPER(TRIM(r.status)) NOT IN ?", []string{"TERMINATED", "DONE", "COMPLETED"}).
		Where("LOWER(TRIM(COALESCE(wi.work_item_type, ''))) <> ?", "review").
		Where("wi.assignee_user_id IN ? AND wi.deleted_at IS NULL", userIDs).
		Where(unscheduledRequirementScopeSQL(), calendarRange.start, endBound, endBound, calendarRange.start).
		Where(`(
			wi.planned_end_at IS NULL
			OR (
				wi.planned_end_at IS NOT NULL
				AND LOWER(TRIM(wi.status)) = 'completed'
				AND wi.planned_start_at < ?
				AND wi.planned_end_at >= ?
			)
		)`, endBound, calendarRange.start)

	if len(spaceIDs) > 0 {
		query = query.Where("p.space_id IN ?", spaceIDs)
	}

	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[string][]scheduleUnscheduledTask)
	for _, r := range rows {
		isCompletedScheduled := isCompletedScheduledWorkItem(r.Status, r.PlannedEndAt)
		if !isCompletedScheduled && !workItemMatchesTaskScope(r.Status, taskScopes) {
			continue
		}
		uid := strings.TrimSpace(r.AssigneeUserID)
		if uid == "" {
			continue
		}
		plannedStart := ""
		if r.PlannedStartAt != nil {
			plannedStart = formatDateStr(*r.PlannedStartAt)
		}
		plannedEnd := ""
		if r.PlannedEndAt != nil {
			plannedEnd = formatDateStr(*r.PlannedEndAt)
		}
		node := ""
		if r.Node != nil {
			node = strings.TrimSpace(*r.Node)
		}
		var estimateDays *float64
		if r.EstimateDays != nil {
			estimateDays = parseScheduleEstimateDaysVal(*r.EstimateDays)
		}
		result[uid] = append(result[uid], scheduleUnscheduledTask{
			WorkItemID:    r.ID,
			RequirementID: r.RequirementID,
			Title:         r.Title,
			Node:          node,
			PlannedStart:  plannedStart,
			PlannedEnd:    plannedEnd,
			Status:        r.Status,
			EstimateDays:  estimateDays,
		})
	}
	return result, nil
}

func buildPersonUnscheduledDemands(
	personUnscheduled map[string][]scheduleUnscheduledTask,
	reqMap map[string]requirementInfo,
) map[string][]scheduleUnscheduledDemand {
	result := make(map[string][]scheduleUnscheduledDemand)
	for uid, tasks := range personUnscheduled {
		grouped := make(map[string]*scheduleUnscheduledDemand)
		for _, task := range tasks {
			reqID := strings.TrimSpace(task.RequirementID)
			if reqID == "" {
				continue
			}
			demand, ok := grouped[reqID]
			if !ok {
				req := reqMap[reqID]
				grouped[reqID] = &scheduleUnscheduledDemand{
					RequirementID: reqID,
					Title:         req.title,
					Status:        req.status,
					Phase:         req.phase,
					StatusText:    req.phase,
				}
				demand = grouped[reqID]
			}
			demand.Tasks = append(demand.Tasks, scheduleTask{
				WorkItemID:   task.WorkItemID,
				Title:        task.Title,
				Node:         task.Node,
				PlannedStart: task.PlannedStart,
				PlannedEnd:   task.PlannedEnd,
				Status:       task.Status,
				EstimateDays: task.EstimateDays,
			})
		}
		if len(grouped) == 0 {
			continue
		}
		demands := make([]scheduleUnscheduledDemand, 0, len(grouped))
		for _, demand := range grouped {
			if isExcludedUnscheduledRequirementStatus(demand.Status) {
				continue
			}
			if !hasUnscheduledDemandTask(*demand) {
				continue
			}
			demand.TotalEstimateDays = sumScheduleTaskEstimateDays(demand.Tasks)
			demands = append(demands, *demand)
		}
		if len(demands) == 0 {
			continue
		}
		result[uid] = demands
	}
	return result
}

func hasUnscheduledDemandTask(demand scheduleUnscheduledDemand) bool {
	for _, task := range demand.Tasks {
		if strings.TrimSpace(task.PlannedEnd) == "" {
			return true
		}
	}
	return false
}

// parseScheduleEstimateDaysVal 将 work_items.estimate_days 解析为浮点估点。
func parseScheduleEstimateDaysVal(v any) *float64 {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case *float64:
		return val
	case float64:
		return &val
	case float32:
		f := float64(val)
		return &f
	case int:
		f := float64(val)
		return &f
	case int64:
		f := float64(val)
		return &f
	case json.Number:
		f, err := val.Float64()
		if err != nil {
			return nil
		}
		return &f
	case []byte:
		return parseScheduleEstimateDaysVal(string(val))
	case string:
		s := strings.TrimSpace(val)
		if s == "" || s == "<nil>" {
			return nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		return &f
	default:
		s := strings.TrimSpace(fmt.Sprintf("%v", val))
		if s == "" || s == "<nil>" {
			return nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		return &f
	}
}

// sumScheduleTaskEstimateDays 汇总任务估点；全部未填时返回 nil（与估点为 0 区分）。
func sumScheduleTaskEstimateDays(tasks []scheduleTask) *float64 {
	var total float64
	hasEstimate := false
	for _, task := range tasks {
		if task.EstimateDays != nil {
			hasEstimate = true
			total += *task.EstimateDays
		}
	}
	if !hasEstimate {
		return nil
	}
	return &total
}

// formatDateVal 将日期字段格式化为 YYYY-MM-DD。
func formatDateVal(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		s := strings.TrimSpace(val)
		if s == "" || s == "<nil>" {
			return ""
		}
		// 尝试解析并格式化
		if t, err := time.Parse("2006-01-02", s); err == nil {
			return t.Format("2006-01-02")
		}
		return s
	case time.Time:
		return val.In(cstTimezone).Format("2006-01-02")
	default:
		s := strings.TrimSpace(fmt.Sprintf("%v", v))
		if s == "" || s == "<nil>" {
			return ""
		}
		return s
	}
}

// batchGetVisibleRequirementIDs 通过 requirements 查询引擎复用 id/in 与 auth_business_ids 过滤，
// 在给定的需求 ID 集合中筛选当前登录人实际可见的需求 ID（仅投影 ID，不触发完整列表聚合）。
func (l *SearchQueryLogic) batchGetVisibleRequirementIDs(reqIDs []string) ([]string, error) {
	if len(reqIDs) == 0 {
		return []string{}, nil
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// 构造一个 requirements 查询请求，用 id/in 过滤，复用与 /api/query/search?entity=requirement 相同的鉴权与条件构建路径。
	req := &QuerySearchRequest{
		Entity: "requirement",
		Filter: QueryFilterNode{
			Field:    "id",
			Operator: "in",
			Value:    reqIDs,
		},
		Page:     1,
		PageSize: len(reqIDs),
	}
	if err := l.ensureQueryEntitySpaceAccess(req); err != nil {
		return nil, err
	}
	resource, err := getQueryResource(req.Entity)
	if err != nil {
		return nil, err
	}

	state := newQueryBuildState(resource)
	state.request = req
	if err := l.validateRequestKeys(req, state); err != nil {
		return nil, err
	}
	whereSQL, whereArgs, err := l.buildFilterSQL(&req.Filter, state)
	if err != nil {
		return nil, err
	}
	defaultWhereSQL, defaultWhereArgs, err := l.buildDefaultFilterSQL(req, resource, state)
	if err != nil {
		return nil, err
	}
	whereSQL, whereArgs = mergeWhereClause(whereSQL, whereArgs, defaultWhereSQL, defaultWhereArgs)

	db := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(fmt.Sprintf("%s %s", resource.Table, resource.Alias))
	for _, join := range state.joinList() {
		db = db.Joins(fmt.Sprintf("%s JOIN %s %s ON %s", join.Type, join.Table, join.Alias, join.On))
	}
	if whereSQL != "" {
		db = db.Where(whereSQL, whereArgs...)
	}

	var rows []struct {
		ID string `gorm:"column:id"`
	}
	if err := db.Select(fmt.Sprintf("%s.id", resource.Alias)).Distinct().Scan(&rows).Error; err != nil {
		return nil, err
	}

	visibleIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if id := strings.TrimSpace(row.ID); id != "" {
			visibleIDs = append(visibleIDs, id)
		}
	}
	return visibleIDs, nil
}

// sortDemands 按 requirementId 升序排序，保证返回顺序稳定。
func sortDemands(demands []scheduleDemand) {
	sort.SliceStable(demands, func(i, j int) bool {
		return demands[i].RequirementID < demands[j].RequirementID
	})
}

func sortUnscheduledDemands(demands []scheduleUnscheduledDemand) {
	sort.SliceStable(demands, func(i, j int) bool {
		return demands[i].RequirementID < demands[j].RequirementID
	})
}

// sortBugs 按 bugId 升序排序，保证返回顺序稳定。
func sortBugs(bugs []scheduleBug) {
	sort.SliceStable(bugs, func(i, j int) bool {
		return bugs[i].BugID < bugs[j].BugID
	})
}

func sortMissions(missions []scheduleMission) {
	sort.SliceStable(missions, func(i, j int) bool {
		if missions[i].PlannedStart == missions[j].PlannedStart {
			return missions[i].MissionID < missions[j].MissionID
		}
		return missions[i].PlannedStart < missions[j].PlannedStart
	})
}

func extractKeywordFromFilter(node *QueryFilterNode) string {
	if node == nil {
		return ""
	}
	if strings.TrimSpace(node.Field) == "keyword" && strings.EqualFold(strings.TrimSpace(node.Operator), "contains") {
		if s, ok := node.Value.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	for i := range node.Children {
		if got := extractKeywordFromFilter(&node.Children[i]); got != "" {
			return got
		}
	}
	return ""
}

func extractDateRangeFromFilter(node *QueryFilterNode) (string, string) {
	if node == nil {
		return "", ""
	}
	op := strings.ToLower(strings.TrimSpace(node.Operator))
	if strings.TrimSpace(node.Field) == "planned_end_at" && (op == "date_range_overlap" || op == "between") {
		ids, err := toStringSlice(node.Value)
		if err == nil && len(ids) >= 2 {
			start := strings.TrimSpace(ids[0])
			end := strings.TrimSpace(ids[1])
			if start != "" && end != "" {
				return start, end
			}
		}
	}
	for i := range node.Children {
		if start, end := extractDateRangeFromFilter(&node.Children[i]); start != "" && end != "" {
			return start, end
		}
	}
	return "", ""
}

func attachScheduleMissions(people []schedulePerson, missions []scheduleMission, unscheduledByUser map[string]int) []schedulePerson {
	if unscheduledByUser == nil {
		unscheduledByUser = map[string]int{}
	}
	byUser := make(map[string][]scheduleMission)
	for _, mission := range missions {
		owner := strings.TrimSpace(mission.OwnerUserID)
		if owner == "" {
			continue
		}
		byUser[owner] = append(byUser[owner], mission)
	}
	indexByUser := make(map[string]int, len(people))
	for i := range people {
		uid := strings.TrimSpace(people[i].UserID)
		indexByUser[uid] = i
		ms := byUser[uid]
		if ms == nil {
			ms = []scheduleMission{}
		}
		sortMissions(ms)
		people[i].Missions = ms
		people[i].ScheduledCount += len(ms)
		people[i].UnscheduledCount += unscheduledByUser[uid]
	}
	for owner, ms := range byUser {
		if _, exists := indexByUser[owner]; exists {
			continue
		}
		sortMissions(ms)
		people = append(people, schedulePerson{
			UserID:             owner,
			ScheduledCount:     len(ms),
			UnscheduledCount:   unscheduledByUser[owner],
			Demands:            []scheduleDemand{},
			UnscheduledDemands: []scheduleUnscheduledDemand{},
			Bugs:               []scheduleBug{},
			Missions:           ms,
		})
		indexByUser[owner] = len(people) - 1
	}
	return people
}

func (l *SearchQueryLogic) batchGetScheduleMissions(spaceID string, filter QueryFilterNode, filterUserIDs []string) ([]scheduleMission, map[string]int, error) {
	empty := map[string]int{}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, empty, nil
	}

	type missionRow struct {
		ID             string     `gorm:"column:id"`
		MissionNo      string     `gorm:"column:mission_no"`
		Title          string     `gorm:"column:title"`
		Priority       string     `gorm:"column:priority"`
		Status         string     `gorm:"column:status"`
		PlannedStartAt *time.Time `gorm:"column:planned_start_at"`
		PlannedEndAt   *time.Time `gorm:"column:planned_end_at"`
		OwnerUserID    string     `gorm:"column:owner_user_id"`
	}

	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("missions").
		Select("missions.id, missions.mission_no, missions.title, missions.priority, missions.status, missions.planned_start_at, missions.planned_end_at, mm.user_id AS owner_user_id").
		Joins("JOIN mission_members mm ON mm.mission_id = missions.id AND mm.deleted_at IS NULL AND mm.member_type = 'OWNER'").
		Where("missions.deleted_at IS NULL AND missions.space_id = ?", spaceID)

	ownerIDs := make([]string, 0, len(filterUserIDs))
	for _, uid := range filterUserIDs {
		uid = strings.TrimSpace(uid)
		if uid != "" && uid != "__empty__" {
			ownerIDs = append(ownerIDs, uid)
		}
	}
	if len(ownerIDs) > 0 {
		query = query.Where("mm.user_id IN ?", ownerIDs)
	}
	if keyword := extractKeywordFromFilter(&filter); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("(missions.title ILIKE ? OR missions.mission_no ILIKE ?)", like, like)
	}
	if scope := extractTaskScopeFromFilter(&filter); scope != nil && len(scope.values) > 0 {
		hasAll := false
		for _, value := range scope.values {
			if value == "all" {
				hasAll = true
				break
			}
		}
		if !hasAll {
			if scope.negated {
				query = query.Where("missions.status NOT IN ?", scope.values)
			} else {
				query = query.Where("missions.status IN ?", scope.values)
			}
		}
	}
	rangeStart, rangeEnd := extractDateRangeFromFilter(&filter)
	if rangeStart != "" && rangeEnd != "" {
		query = query.Where(`(
			(missions.planned_start_at IS NOT NULL AND missions.planned_end_at IS NOT NULL
				AND missions.planned_start_at::date <= ?::date AND missions.planned_end_at::date >= ?::date)
			OR missions.planned_end_at IS NULL
		)`, rangeEnd, rangeStart)
	}

	var rows []missionRow
	if err := query.Find(&rows).Error; err != nil {
		return nil, nil, err
	}

	scheduled := make([]scheduleMission, 0, len(rows))
	unscheduledByUser := make(map[string]int)
	for _, row := range rows {
		owner := strings.TrimSpace(row.OwnerUserID)
		if owner == "" {
			continue
		}
		plannedStart := ""
		plannedEnd := ""
		if row.PlannedStartAt != nil {
			plannedStart = formatDateVal(*row.PlannedStartAt)
		}
		if row.PlannedEndAt != nil {
			plannedEnd = formatDateVal(*row.PlannedEndAt)
		}
		if plannedEnd == "" {
			unscheduledByUser[owner]++
			continue
		}
		scheduled = append(scheduled, scheduleMission{
			MissionID:    strings.TrimSpace(row.ID),
			MissionNo:    formatMissionNo(row.MissionNo),
			Title:        strings.TrimSpace(row.Title),
			Priority:     strings.TrimSpace(row.Priority),
			Status:       strings.TrimSpace(row.Status),
			PlannedStart: plannedStart,
			PlannedEnd:   plannedEnd,
			OwnerUserID:  owner,
		})
	}
	return scheduled, unscheduledByUser, nil
}
