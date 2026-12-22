package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
)

// ── request / response types ──────────────────────────────────────────────────

type aiQueryFilters struct {
	Status   []string `json:"status"`
	Priority []string `json:"priority"`
	// participant: "me" 或 user_id — 需求中的任何参与角色（PM/提案人/创建人/参与人）
	// 对 requirement_nodes 同义：直接 assignee 或多人排期成员
	Participant string `json:"participant"`
	// 保留旧字段向后兼容，若 participant 未设则读此字段
	Assignee       string `json:"assignee"`
	Actor          string `json:"actor"`           // for audit_logs: "me" or user_id
	DeadlineBefore string `json:"deadline_before"` // ISO date YYYY-MM-DD
	DeadlineAfter  string `json:"deadline_after"`
	CreatedAfter   string `json:"created_after"`
	Keyword        string `json:"keyword"`       // title fuzzy search
	NameKeyword    string `json:"name"`          // for users
	ResourceType   string `json:"resource_type"` // for audit_logs
	// F25：按需求编号（REQ-xxxx）精确取需求。**新增字段，不改 keyword 的既有语义**——
	// keyword 是标题模糊搜索，历史调用方（含 agent 读工具）都按这个语义在用，
	// 把编号混进去会改变它们的行为。
	//
	// 用途：Abee 批量建单改由 subagent 执行后，主线程拿不到建单工具结果，前端据以生成
	// 可点链接的实体池是空的，回执里的 REQ-xxxx 点不动（Bug 侧 /api/bugs?keyword 已能
	// 按编号精确命中，需求侧此前没有任何入口）。前端拿回执文本里的编号来此精确回查，
	// 跳转目标仍然只来自后端返回的稳定 ID，不从模型文本里猜。
	//
	// 多个编号用逗号分隔，一次查完一批，避免 N 条需求发 N 个请求。
	RequirementNo string `json:"requirement_no"`
	Space          string `json:"space"`         // 空间名关键词（模糊）— requirements 过滤 / projects 过滤
}

type aiQuerySort struct {
	Field string `json:"field"` // deadline | priority | updated_at | created_at
	Order string `json:"order"` // asc | desc
}

type aiQueryRequest struct {
	Entity  string         `json:"entity"`
	Filters aiQueryFilters `json:"filters"`
	Include []string       `json:"include"`
	Sort    *aiQuerySort   `json:"sort"`
	Limit   int            `json:"limit"`
}

type aiQueryAccess struct {
	UserID string
	// 可见空间范围，对齐 /api/spaces 口径（ctxkey.GetListScope）：
	//   HasSpaceScope=false → 无范围限制（系统管理员，可见全部空间）
	//   HasSpaceScope=true 且 VisibleSpaceIDs 非空 → 仅这些空间可见
	//   HasSpaceScope=true 且 VisibleSpaceIDs 为空 → 用户看不到任何空间
	HasSpaceScope   bool
	VisibleSpaceIDs []string
}

type aiQueryResult struct {
	Entity string                   `json:"entity"`
	Total  int64                    `json:"total"`
	Items  []map[string]interface{} `json:"items"`
}

var allowedEntities = map[string]bool{
	"requirements":      true,
	"requirement_nodes": true,
	"audit_logs":        true,
	"users":             true,
	"projects":          true,
	"spaces":            true,
}

// AIQueryHandler POST /api/query
func AIQueryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(ctxkey.UserIDKey).(string)
		if !ok || userID == "" {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusUnauthorized, Message: "未获取到用户信息"})
			return
		}
		var req aiQueryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusBadRequest, Message: "请求体解析失败"})
			return
		}
		access := buildAIQueryAccessFromContext(r.Context(), userID)
		result, err := runAIQuery(r.Context(), svcCtx.DefaultDB, req, access)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusInternalServerError, Message: err.Error()})
			return
		}
		httpx.OkJsonCtx(r.Context(), w, map[string]interface{}{"code": 200, "message": "success", "data": result})
	}
}

// AIQueryBatchHandler POST /api/query/batch
func AIQueryBatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(ctxkey.UserIDKey).(string)
		if !ok || userID == "" {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusUnauthorized, Message: "未获取到用户信息"})
			return
		}
		var body struct {
			Queries []struct {
				Alias   string         `json:"alias"`
				Entity  string         `json:"entity"`
				Filters aiQueryFilters `json:"filters"`
				Include []string       `json:"include"`
				Sort    *aiQuerySort   `json:"sort"`
				Limit   int            `json:"limit"`
			} `json:"queries"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusBadRequest, Message: "请求体解析失败"})
			return
		}
		if len(body.Queries) == 0 || len(body.Queries) > 5 {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusBadRequest, Message: "queries 数量须在 1-5 之间"})
			return
		}
		access := buildAIQueryAccessFromContext(r.Context(), userID)
		batchData := make(map[string]interface{})
		for _, q := range body.Queries {
			res, err := runAIQuery(r.Context(), svcCtx.DefaultDB, aiQueryRequest{
				Entity:  q.Entity,
				Filters: q.Filters,
				Include: q.Include,
				Sort:    q.Sort,
				Limit:   q.Limit,
			}, access)
			if err != nil {
				batchData[q.Alias] = map[string]interface{}{"error": err.Error()}
			} else {
				batchData[q.Alias] = res
			}
		}
		httpx.OkJsonCtx(r.Context(), w, map[string]interface{}{"code": 200, "message": "success", "data": batchData})
	}
}

func runAIQuery(ctx context.Context, db *gorm.DB, req aiQueryRequest, access aiQueryAccess) (*aiQueryResult, error) {
	if !allowedEntities[req.Entity] {
		return nil, fmt.Errorf("不支持的实体: %s", req.Entity)
	}
	limit := req.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	switch req.Entity {
	case "requirements":
		return queryAIRequirements(ctx, db, req, access, limit)
	case "requirement_nodes":
		return queryAIRequirementNodes(ctx, db, req, access, limit)
	case "audit_logs":
		return queryAIAuditLogs(ctx, db, req, access, limit)
	case "users":
		return queryAIUsers(ctx, db, req, limit)
	case "projects":
		return queryAIProjects(ctx, db, req, access, limit)
	case "spaces":
		return queryAISpaces(ctx, db, req, access, limit)
	}
	return nil, fmt.Errorf("不支持的实体: %s", req.Entity)
}

// ── entity query functions ─────────────────────────────────────────────────────

func queryAIRequirements(ctx context.Context, db *gorm.DB, req aiQueryRequest, access aiQueryAccess, limit int) (*aiQueryResult, error) {
	hasAssigneeInfo := aiContainsStr(req.Include, "assignee_info")
	hasNodes := aiContainsStr(req.Include, "requirement_nodes")
	hasSpaceInfo := aiContainsStr(req.Include, "space_info")
	userID := access.UserID

	selectCols := `r.id, r.requirement_no, r.title, r.status, r.priority,
		r.pm_user_id, r.proposer_user_id, r.expected_release_at,
		r.started_at, r.completed_at, r.created_at, r.updated_at,
		r.business_id, r.project_id, r.is_urgent`
	if hasAssigneeInfo {
		selectCols += `, u.username as assignee_name`
	}
	// space_info：需求 -> 项目 -> 空间，附加 space_id / space_name
	if hasSpaceInfo {
		selectCols += `, pj.space_id, sp.name AS space_name`
	}

	q := db.WithContext(ctx).Table("requirements r").Where("r.deleted_at IS NULL")
	if hasAssigneeInfo {
		q = q.Joins("LEFT JOIN users u ON u.id = r.pm_user_id AND u.deleted_at IS NULL")
	}
	if hasSpaceInfo {
		q = q.Joins("LEFT JOIN projects pj ON pj.id = r.project_id AND pj.deleted_at IS NULL").
			Joins("LEFT JOIN spaces sp ON sp.id = pj.space_id AND sp.deleted_at IS NULL")
	}

	// Resolve participant filter early — needed to decide scope fallback strategy.
	f := req.Filters
	participantFilter := f.Participant
	if participantFilter == "" {
		participantFilter = f.Assignee
	}
	// Resolve "me" to the actual user ID so the scope check below can treat it uniformly.
	resolvedParticipant := participantFilter
	if resolvedParticipant == "me" {
		resolvedParticipant = userID
	}

	// If no explicit participant is given, default to current user's requirements.
	if resolvedParticipant == "" || resolvedParticipant == userID {
		// No scope and no explicit other-user filter → default to current user's requirements.
		q = q.Where(aiParticipantCondition("r"), userID, userID, userID, userID, userID, userID)
	}

	if len(f.Status) > 0 {
		if statuses := aiNormalizeRequirementStatuses(f.Status); len(statuses) > 0 {
			q = q.Where("r.status IN ?", statuses)
		}
	}
	if len(f.Priority) > 0 {
		q = q.Where("r.priority IN ?", f.Priority)
	}

	// Apply participant filter (covers PM + proposer + created_by + any participant role).
	if resolvedParticipant != "" && resolvedParticipant != userID {
		// Querying another user's requirements — apply their participation condition.
		q = q.Where(aiParticipantCondition("r"), resolvedParticipant, resolvedParticipant, resolvedParticipant, resolvedParticipant, resolvedParticipant, resolvedParticipant)
	} else if participantFilter == "me" {
		// Explicit "me" filter on top of scope — already applied above, no-op here.
	}
	if f.Keyword != "" {
		q = q.Where("r.title ILIKE ?", "%"+f.Keyword+"%")
	}
	// F25：按编号精确取（IN 而非 ILIKE——编号是精确值，模糊匹配会让 REQ-232 命中
	// REQ-2320..2329，生成指向错误需求的链接，比不给链接更糟）。
	if nos := aiSplitCsv(f.RequirementNo); len(nos) > 0 {
		q = q.Where("r.requirement_no IN ?", nos)
	}
	// space：按空间名模糊过滤。对齐生产口径 需求 -> 项目(projects.space_id) -> 空间(spaces.name)。
	if f.Space != "" {
		q = q.Where(`r.project_id IN (
			SELECT p.id FROM projects p
			JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
			WHERE p.deleted_at IS NULL AND s.name ILIKE ?)`, "%"+f.Space+"%")
	}
	// 涉及空间维度（space 过滤或 space_info include）时，把需求收敛到当前用户可见的空间内。
	if (f.Space != "" || hasSpaceInfo) && access.HasSpaceScope {
		if len(access.VisibleSpaceIDs) == 0 {
			return &aiQueryResult{Entity: "requirements", Total: 0, Items: []map[string]interface{}{}}, nil
		}
		q = q.Where(`r.project_id IN (
			SELECT id FROM projects WHERE deleted_at IS NULL AND space_id IN ?)`, access.VisibleSpaceIDs)
	}
	if f.DeadlineBefore != "" {
		if t, err := time.Parse("2006-01-02", f.DeadlineBefore); err == nil {
			q = q.Where("r.expected_release_at <= ?", t)
		}
	}
	if f.DeadlineAfter != "" {
		if t, err := time.Parse("2006-01-02", f.DeadlineAfter); err == nil {
			q = q.Where("r.expected_release_at >= ?", t)
		}
	}

	orderClause := aiRequirementOrderClause(req.Sort)

	var items []map[string]interface{}
	if err := q.Select(selectCols).Order(orderClause).Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}

	// Include requirement_nodes (separate query, grouped by requirement_id)
	if hasNodes && len(items) > 0 {
		reqIDs := make([]string, 0, len(items))
		for _, item := range items {
			if id, ok := item["id"].(string); ok {
				reqIDs = append(reqIDs, id)
			}
		}
		var nodes []map[string]interface{}
		db.WithContext(ctx).Table("requirement_nodes").
			Select("id, requirement_id, title, node_type, status, assignee_user_id, planned_start_at, planned_end_at, started_at, completed_at").
			Where("requirement_id IN ? AND deleted_at IS NULL", reqIDs).
			Scan(&nodes)
		grouped := make(map[string][]map[string]interface{})
		for _, n := range nodes {
			if rid, ok := n["requirement_id"].(string); ok {
				grouped[rid] = append(grouped[rid], n)
			}
		}
		for i, item := range items {
			if id, ok := item["id"].(string); ok {
				if grouped[id] != nil {
					items[i]["nodes"] = grouped[id]
				} else {
					items[i]["nodes"] = []map[string]interface{}{}
				}
			}
		}
	}

	return &aiQueryResult{Entity: "requirements", Total: int64(len(items)), Items: items}, nil
}

func queryAIRequirementNodes(ctx context.Context, db *gorm.DB, req aiQueryRequest, access aiQueryAccess, limit int) (*aiQueryResult, error) {
	hasReqInfo := aiContainsStr(req.Include, "requirement_info")
	userID := access.UserID

	selectCols := `rn.id, rn.requirement_id, rn.title, rn.node_type, rn.status,
		rn.assignee_user_id, rn.planned_start_at, rn.planned_end_at,
		rn.started_at, rn.completed_at`
	if hasReqInfo {
		selectCols += `, req.title as requirement_title, req.priority as requirement_priority, req.status as requirement_status`
	}

	q := db.WithContext(ctx).Table("requirement_nodes rn").Where("rn.deleted_at IS NULL")
	if hasReqInfo {
		q = q.Joins("LEFT JOIN requirements req ON req.id = rn.requirement_id AND req.deleted_at IS NULL")
	}

	// Resolve participant filter early.
	f := req.Filters
	nodeParticipantFilter := f.Participant
	if nodeParticipantFilter == "" {
		nodeParticipantFilter = f.Assignee
	}
	resolvedNodeParticipant := nodeParticipantFilter
	if resolvedNodeParticipant == "me" {
		resolvedNodeParticipant = userID
	}

	// If no explicit participant is given, default to current user's nodes.
	if resolvedNodeParticipant == "" || resolvedNodeParticipant == userID {
		q = q.Where(aiNodeParticipantCondition("rn"), userID, userID)
	}

	// Apply participant filter.
	if resolvedNodeParticipant != "" && resolvedNodeParticipant != userID {
		q = q.Where(aiNodeParticipantCondition("rn"), resolvedNodeParticipant, resolvedNodeParticipant)
	} else if nodeParticipantFilter == "me" {
		// Explicit "me" already applied via scope fallback above.
	}
	if len(f.Status) > 0 {
		if statuses := aiNormalizeNodeStatuses(f.Status); len(statuses) > 0 {
			q = q.Where("rn.status IN ?", statuses)
		}
	}
	after, hasAfter := aiParseDateStart(f.DeadlineAfter)
	beforeEnd, hasBefore := aiParseDateEndExclusive(f.DeadlineBefore)
	if hasAfter && hasBefore {
		q = q.Where("rn.planned_start_at < ? AND rn.planned_end_at >= ?", beforeEnd, after)
	} else {
		if hasBefore {
			q = q.Where("rn.planned_end_at < ?", beforeEnd)
		}
		if hasAfter {
			q = q.Where("rn.planned_end_at >= ?", after)
		}
	}

	orderClause := "rn.planned_end_at ASC"
	if req.Sort != nil {
		dir := aiSortDir(req.Sort.Order)
		if req.Sort.Field == "status" {
			orderClause = "rn.status " + dir
		} else {
			orderClause = "rn.planned_end_at " + dir
		}
	}

	var items []map[string]interface{}
	if err := q.Select(selectCols).Order(orderClause).Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return &aiQueryResult{Entity: "requirement_nodes", Total: int64(len(items)), Items: items}, nil
}

func queryAIAuditLogs(ctx context.Context, db *gorm.DB, req aiQueryRequest, access aiQueryAccess, limit int) (*aiQueryResult, error) {
	hasReqInfo := aiContainsStr(req.Include, "requirement_info")
	userID := access.UserID

	selectCols := `al.id, al.resource_type, al.resource_id, al.action_type, al.actor_id, al.actor_name, al.created_at`
	if hasReqInfo {
		selectCols += `, req.title as requirement_title`
	}

	q := db.WithContext(ctx).Table("audit_logs al")
	if hasReqInfo {
		q = q.Joins("LEFT JOIN requirements req ON req.id = al.resource_id AND al.resource_type = 'REQUIREMENT' AND req.deleted_at IS NULL")
	}

	f := req.Filters
	// Default to current user's activity
	if f.Actor == "" || f.Actor == "me" {
		q = q.Where("al.actor_id = ?", userID)
	} else {
		q = q.Where("al.actor_id = ?", f.Actor)
	}
	if f.ResourceType != "" {
		q = q.Where("al.resource_type = ?", strings.ToUpper(f.ResourceType))
	}
	if f.CreatedAfter != "" {
		if t, err := time.Parse("2006-01-02", f.CreatedAfter); err == nil {
			q = q.Where("al.created_at >= ?", t)
		}
	}

	var items []map[string]interface{}
	if err := q.Select(selectCols).Order("al.created_at DESC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return &aiQueryResult{Entity: "audit_logs", Total: int64(len(items)), Items: items}, nil
}

func queryAIUsers(ctx context.Context, db *gorm.DB, req aiQueryRequest, limit int) (*aiQueryResult, error) {
	q := db.WithContext(ctx).Table("users u").Where("u.status != 'DISABLED'")
	f := req.Filters
	if f.NameKeyword != "" {
		q = q.Where("u.username ILIKE ?", "%"+f.NameKeyword+"%")
	}
	var items []map[string]interface{}
	if err := q.Select("u.id, u.user_key, u.username, u.department, u.status").
		Order("u.username ASC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return &aiQueryResult{Entity: "users", Total: int64(len(items)), Items: items}, nil
}

// queryAIProjects 查询项目及其所属空间。
// 关联链路对齐生产：projects.space_id -> spaces.id（spaces.name 用于展示）。
// 支持两个方向：
//   - "某空间有哪些项目"：filters.space 传空间名关键词（模糊）
//   - "某项目在哪个空间"：filters.keyword 传项目名关键词，返回 space_name
// 结果始终收敛到当前用户可见的空间（对齐 /api/spaces 口径）。
func queryAIProjects(ctx context.Context, db *gorm.DB, req aiQueryRequest, access aiQueryAccess, limit int) (*aiQueryResult, error) {
	// 用户看不到任何空间 → 直接空结果
	if access.HasSpaceScope && len(access.VisibleSpaceIDs) == 0 {
		return &aiQueryResult{Entity: "projects", Total: 0, Items: []map[string]interface{}{}}, nil
	}

	q := db.WithContext(ctx).Table("projects p").
		Joins("LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL").
		Where("p.deleted_at IS NULL")

	// 仅可见空间内的项目
	if access.HasSpaceScope {
		q = q.Where("p.space_id IN ?", access.VisibleSpaceIDs)
	}

	f := req.Filters
	if f.Space != "" {
		q = q.Where("s.name ILIKE ?", "%"+f.Space+"%")
	}
	if f.Keyword != "" {
		q = q.Where("p.name ILIKE ?", "%"+f.Keyword+"%")
	}
	if f.NameKeyword != "" {
		q = q.Where("p.name ILIKE ?", "%"+f.NameKeyword+"%")
	}

	var items []map[string]interface{}
	if err := q.Select("p.id, p.project_key, p.name, p.status, p.space_id, s.name AS space_name").
		Order("p.created_at DESC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return &aiQueryResult{Entity: "projects", Total: int64(len(items)), Items: items}, nil
}

// queryAISpaces 返回当前用户可见的空间列表（对齐 /api/spaces 口径）。
//   - 系统管理员（HasSpaceScope=false）：返回全部空间
//   - 普通用户：仅返回 VisibleSpaceIDs 内的空间
//   - 无可见空间：返回空
// 过滤字段 name / keyword 均对空间名做模糊匹配。
func queryAISpaces(ctx context.Context, db *gorm.DB, req aiQueryRequest, access aiQueryAccess, limit int) (*aiQueryResult, error) {
	if access.HasSpaceScope && len(access.VisibleSpaceIDs) == 0 {
		return &aiQueryResult{Entity: "spaces", Total: 0, Items: []map[string]interface{}{}}, nil
	}

	q := db.WithContext(ctx).Table("spaces s").Where("s.deleted_at IS NULL")
	if access.HasSpaceScope {
		q = q.Where("s.id IN ?", access.VisibleSpaceIDs)
	}

	f := req.Filters
	if f.NameKeyword != "" {
		q = q.Where("s.name ILIKE ?", "%"+f.NameKeyword+"%")
	}
	if f.Keyword != "" {
		q = q.Where("s.name ILIKE ?", "%"+f.Keyword+"%")
	}

	var items []map[string]interface{}
	if err := q.Select("s.id, s.name, s.description, s.status").
		Order("s.name ASC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return &aiQueryResult{Entity: "spaces", Total: int64(len(items)), Items: items}, nil
}

// ── helpers ────────────────────────────────────────────────────────────────────

func buildAIQueryAccessFromContext(ctx context.Context, userID string) aiQueryAccess {
	access := aiQueryAccess{UserID: strings.TrimSpace(userID)}
	if scope, hasScope := ctxkey.GetListScope(ctx); hasScope {
		access.HasSpaceScope = true
		access.VisibleSpaceIDs = scope.SpaceIDs
	}
	return access
}

// aiParticipantCondition 返回"用户参与需求"的 SQL 条件（6 个占位符均为 userID）。
// 对齐生产 lifecycle_workbench_feed.go 的 6 路判断：
//  1. created_by               — 创建人
//  2. pm_user_id               — PM / 负责人
//  3. proposer_user_id         — 提案人
//  4. requirement_participants — 任意角色正式参与者（PD/BE/FE/UI/QC 等）
//  5. requirement_nodes.assignee_user_id — 直接被分配节点（BE/FE 常见）
//  6. requirement_node_members.user_id   — 多人排期成员
//
// tableAlias 为 requirements 表别名，例如 "r"。
func aiParticipantCondition(tableAlias string) string {
	// 对齐 lifecycle_workbench_feed.go 的 6 路判断：
	// pm / proposer / creator / formal-participant / node-assignee / node-member
	// requirement_node_members 直接带 requirement_id，无需 JOIN requirement_nodes。
	return fmt.Sprintf(
		`(%s.pm_user_id = ? OR %s.proposer_user_id = ? OR %s.created_by = ?
		 OR EXISTS (SELECT 1 FROM requirement_participants rp
		            WHERE rp.requirement_id = %s.id AND rp.user_id = ? AND rp.deleted_at IS NULL)
		 OR EXISTS (SELECT 1 FROM requirement_nodes rn_p
		            WHERE rn_p.requirement_id = %s.id AND rn_p.assignee_user_id = ? AND rn_p.deleted_at IS NULL)
		 OR EXISTS (SELECT 1 FROM requirement_node_members rnm_p
		            WHERE rnm_p.requirement_id = %s.id AND rnm_p.user_id = ? AND rnm_p.deleted_at IS NULL))`,
		tableAlias, tableAlias, tableAlias, tableAlias, tableAlias, tableAlias,
	)
}

// aiNodeParticipantCondition 返回"用户参与节点"的 SQL 条件（2 个占位符均为 userID）。
// 涵盖：单人 assignee_user_id、多人排期（requirement_node_members 表）。
// tableAlias 为 requirement_nodes 表别名，例如 "rn"。
func aiNodeParticipantCondition(tableAlias string) string {
	return fmt.Sprintf(
		`(%s.assignee_user_id = ? OR EXISTS (
			SELECT 1 FROM requirement_node_members rnm
			WHERE rnm.requirement_node_id = %s.id AND rnm.user_id = ? AND rnm.deleted_at IS NULL
		))`,
		tableAlias, tableAlias,
	)
}

// aiSplitCsv 把逗号分隔的入参切成去空白、去空项、去重的切片。
// F25：给 requirement_no 批量精确过滤用——一次查一批，避免 N 条需求发 N 个请求。
// 去重是为了不让重复编号把 IN 列表撑大；上限 50 与 aiQuery 的 limit 上限同量级，
// 防止有人塞进来一个超长列表把 SQL 打爆。
func aiSplitCsv(raw string) []string {
	const maxItems = 50
	out := make([]string, 0, 8)
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		v := strings.TrimSpace(part)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
		if len(out) >= maxItems {
			break
		}
	}
	return out
}

func aiContainsStr(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

func aiNormalizeRequirementStatuses(statuses []string) []string {
	mapped := make([]string, 0, len(statuses))
	seen := make(map[string]bool)
	for _, status := range statuses {
		for _, next := range aiRequirementStatusAliases(status) {
			if next == "" || seen[next] {
				continue
			}
			seen[next] = true
			mapped = append(mapped, next)
		}
	}
	return mapped
}

func aiRequirementStatusAliases(status string) []string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "IN_PROGRESS", "ACTIVE":
		return []string{"ACTIVE"}
	case "COMPLETED", "DONE":
		return []string{"DONE"}
	case "CANCELLED", "TERMINATED":
		return []string{"TERMINATED"}
	case "PENDING", "PENDING_START":
		return []string{"PENDING"}
	default:
		trimmed := strings.TrimSpace(status)
		if trimmed == "" {
			return nil
		}
		return []string{trimmed}
	}
}

func aiNormalizeNodeStatuses(statuses []string) []string {
	mapped := make([]string, 0, len(statuses))
	seen := make(map[string]bool)
	for _, status := range statuses {
		for _, next := range aiNodeStatusAliases(status) {
			if next == "" || seen[next] {
				continue
			}
			seen[next] = true
			mapped = append(mapped, next)
		}
	}
	return mapped
}

func aiNodeStatusAliases(status string) []string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "IN_PROGRESS", "ACTIVE", "RUNNING":
		return []string{"active"}
	case "COMPLETED", "DONE":
		return []string{"done"}
	case "PENDING", "TODO":
		return []string{"pending"}
	case "SKIPPED":
		return []string{"skipped"}
	case "BLOCKED":
		return []string{"active", "pending"}
	default:
		trimmed := strings.TrimSpace(status)
		if trimmed == "" {
			return nil
		}
		return []string{strings.ToLower(trimmed)}
	}
}

func aiParseDateStart(value string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func aiParseDateEndExclusive(value string) (time.Time, bool) {
	t, ok := aiParseDateStart(value)
	if !ok {
		return time.Time{}, false
	}
	return t.AddDate(0, 0, 1), true
}

func aiSortDir(order string) string {
	if strings.ToLower(order) == "desc" {
		return "DESC"
	}
	return "ASC"
}

func aiRequirementOrderClause(sort *aiQuerySort) string {
	if sort == nil {
		return "r.updated_at DESC"
	}
	dir := aiSortDir(sort.Order)
	switch sort.Field {
	case "deadline":
		return "r.expected_release_at " + dir
	case "priority":
		// Support both P0/P1/P2/P3 and CRITICAL/HIGH/MEDIUM/LOW
		return fmt.Sprintf(
			`CASE r.priority WHEN 'P0' THEN 1 WHEN 'CRITICAL' THEN 1 WHEN 'P1' THEN 2 WHEN 'HIGH' THEN 2 WHEN 'P2' THEN 3 WHEN 'MEDIUM' THEN 3 WHEN 'P3' THEN 4 WHEN 'LOW' THEN 4 ELSE 5 END %s`,
			dir,
		)
	case "created_at":
		return "r.created_at " + dir
	default:
		return "r.updated_at " + dir
	}
}
