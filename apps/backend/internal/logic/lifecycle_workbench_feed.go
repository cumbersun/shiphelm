package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

type myActivityFeedRow struct {
	EventType        string    `gorm:"column:event_type"`
	RequirementID    string    `gorm:"column:requirement_id"`
	RequirementTitle string    `gorm:"column:requirement_title"`
	NodeCode         string    `gorm:"column:node_code"`
	NodeTitle        string    `gorm:"column:node_title"`
	ActorID          string    `gorm:"column:actor_id"`
	Status           string    `gorm:"column:status"`
	EventAt          time.Time `gorm:"column:event_at"`
}

// myActivityFeedBaseSQL 是 related + events 两个 CTE 的公共部分；list 与 count 共用，
// 仅在其后拼接不同的外层 SELECT（带相同的过滤谓词），保证两者口径一致。
// 占位参数固定为 6 个 userID（related CTE 内）。
const myActivityFeedBaseSQL = `
WITH related AS (
	SELECT DISTINCT r.id
	FROM requirements r
	LEFT JOIN requirement_participants rp ON rp.requirement_id = r.id AND rp.deleted_at IS NULL
	LEFT JOIN requirement_phases ph ON ph.requirement_id = r.id AND ph.deleted_at IS NULL
	LEFT JOIN requirement_nodes n ON n.requirement_phase_id = ph.id AND n.deleted_at IS NULL
	LEFT JOIN requirement_node_members nm ON nm.requirement_node_id = n.id AND nm.deleted_at IS NULL
	WHERE r.deleted_at IS NULL
	  AND r.status <> 'TERMINATED'
	  AND (
		r.created_by = ?
		OR r.pm_user_id = ?
		OR r.proposer_user_id = ?
		OR rp.user_id = ?
		OR n.assignee_user_id = ?
		OR nm.user_id = ?
	  )
),
events AS (
	SELECT
		'requirement_created'::text AS event_type,
		r.id AS requirement_id,
		r.title AS requirement_title,
		''::text AS node_code,
		''::text AS node_title,
		COALESCE(r.created_by::text, '') AS actor_id,
		r.status AS status,
		r.created_at AS event_at
	FROM requirements r
	INNER JOIN related rel ON rel.id = r.id
	WHERE r.deleted_at IS NULL

	UNION ALL

	SELECT
		'requirement_updated'::text,
		r.id,
		r.title,
		''::text,
		''::text,
		COALESCE(r.updated_by::text, '') AS actor_id,
		r.status,
		r.updated_at
	FROM requirements r
	INNER JOIN related rel ON rel.id = r.id
	WHERE r.deleted_at IS NULL
	  AND r.updated_at > r.created_at + interval '2 seconds'

	UNION ALL

	SELECT
		CASE WHEN LOWER(n.status) IN ('done', 'skipped') THEN 'node_completed' ELSE 'node_updated' END,
		r.id,
		r.title,
		n.node_code,
		COALESCE(n.title, n.node_code),
		COALESCE(
			NULLIF(n.closed_by_user_id::text, ''),
			(
				SELECT NULLIF(nm.completed_by_user_id::text, '')
				FROM requirement_node_members nm
				WHERE nm.requirement_node_id = n.id
				  AND nm.deleted_at IS NULL
				  AND nm.completed_by_user_id IS NOT NULL
				ORDER BY nm.completed_at DESC NULLS LAST, nm.updated_at DESC
				LIMIT 1
			),
			NULLIF(n.updated_by::text, ''),
			NULLIF(n.assignee_user_id::text, ''),
			''
		) AS actor_id,
		n.status,
		n.updated_at
	FROM requirement_nodes n
	INNER JOIN requirements r ON r.id = n.requirement_id
	INNER JOIN related rel ON rel.id = r.id
	WHERE n.deleted_at IS NULL
	  AND r.deleted_at IS NULL
	  AND n.updated_at > n.created_at + interval '2 seconds'
)`

// 允许的 eventType 取值（与 SQL events CTE 产出的判别码一致）。
var myActivityFeedEventTypes = map[string]struct{}{
	"requirement_created": {},
	"requirement_updated": {},
	"node_completed":      {},
	"node_updated":        {},
}

// buildMyActivityFeedFilter 根据查询条件构造外层过滤谓词、可选 JOIN 与对应参数。
// userID 用于 scope=self/others 的 actor 比较；keyword 需要 username 时才 JOIN users。
func buildMyActivityFeedFilter(q *types.MyActivityFeedQuery, userID string) (join string, where string, args []any) {
	var preds strings.Builder
	switch q.Scope {
	case "self":
		preds.WriteString(" AND e.actor_id = ?")
		args = append(args, userID)
	case "others":
		preds.WriteString(" AND e.actor_id <> ? AND e.actor_id <> ''")
		args = append(args, userID)
	}
	if _, ok := myActivityFeedEventTypes[q.EventType]; ok {
		preds.WriteString(" AND e.event_type = ?")
		args = append(args, q.EventType)
	}
	if q.WithNode {
		preds.WriteString(" AND e.event_type IN ('node_completed','node_updated')")
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		join = " LEFT JOIN public.users u ON u.id = e.actor_id "
		like := "%" + kw + "%"
		preds.WriteString(" AND (e.requirement_title ILIKE ? OR e.node_title ILIKE ? OR u.username ILIKE ?)")
		args = append(args, like, like, like)
	}
	return join, preds.String(), args
}

// ListMyActivityFeed 返回与当前用户相关的需求/节点变动，按 event_at 排序。
// 筛选（scope/eventType/withNode/keyword）与计数全部下推到服务端，list 与 count 共用同一套谓词。
func (l *LifecycleAPILogic) ListMyActivityFeed(q *types.MyActivityFeedQuery) (*types.MyActivityFeedResponse, error) {
	if q == nil {
		q = &types.MyActivityFeedQuery{}
	}
	page, pageSize := q.Page, q.PageSize
	userID := l.currentLifecycleMemberUserID()
	if userID == "" || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return &types.MyActivityFeedResponse{List: []types.MyActivityFeedItem{}, Total: 0, Page: page, PageSize: pageSize}, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 30
	}
	if pageSize > 100 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize

	// 排序方向白名单化，绝不拼接原始输入。
	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(q.Sort), "asc") {
		dir = "ASC"
	}

	// related CTE 固定 6 个 userID 占位，其后接筛选谓词参数。
	baseArgs := []any{userID, userID, userID, userID, userID, userID}
	join, where, filterArgs := buildMyActivityFeedFilter(q, userID)

	countSQL := myActivityFeedBaseSQL + "\nSELECT COUNT(*) FROM events e" + join + " WHERE 1=1" + where
	countArgs := append(append([]any{}, baseArgs...), filterArgs...)

	var total int64
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(countSQL, countArgs...).
		Scan(&total).Error; err != nil {
		return nil, err
	}

	listSQL := myActivityFeedBaseSQL +
		"\nSELECT e.event_type, e.requirement_id, e.requirement_title, e.node_code, e.node_title, e.actor_id, e.status, e.event_at" +
		"\nFROM events e" + join + " WHERE 1=1" + where +
		"\nORDER BY e.event_at " + dir + "\nLIMIT ? OFFSET ?"
	listArgs := append(append(append([]any{}, baseArgs...), filterArgs...), pageSize, offset)

	var rows []myActivityFeedRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(listSQL, listArgs...).
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	actorIDs := make(map[string]struct{})
	for _, row := range rows {
		if id := strings.TrimSpace(row.ActorID); id != "" {
			actorIDs[id] = struct{}{}
		}
	}
	actorNames := l.loadUsernamesByIDs(actorIDs)

	list := make([]types.MyActivityFeedItem, 0, len(rows))
	for _, row := range rows {
		actorID := strings.TrimSpace(row.ActorID)
		actorName := actorNames[actorID]
		if actorName == "" && actorID != "" {
			actorName = actorID
		}
		isSelf := actorID != "" && actorID == userID
		item := types.MyActivityFeedItem{
			ID:               buildMyActivityFeedID(row),
			EventType:        row.EventType,
			ActorUserID:      actorID,
			ActorName:        actorName,
			IsSelf:           isSelf,
			ActionText:       buildMyActivityActionText(row),
			RequirementID:    row.RequirementID,
			RequirementTitle: row.RequirementTitle,
			NodeCode:         strings.TrimSpace(row.NodeCode),
			NodeTitle:        strings.TrimSpace(row.NodeTitle),
			Status:           strings.TrimSpace(row.Status),
			StatusText:       buildMyActivityStatusText(row),
			UpdatedAt:        row.EventAt.UnixMilli(),
		}
		list = append(list, item)
	}

	return &types.MyActivityFeedResponse{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func (l *LifecycleAPILogic) loadUsernamesByIDs(ids map[string]struct{}) map[string]string {
	result := make(map[string]string, len(ids))
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil || len(ids) == 0 {
		return result
	}
	idList := make([]string, 0, len(ids))
	for id := range ids {
		idList = append(idList, id)
	}
	rows, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, idList)
	if err != nil {
		return result
	}
	for _, row := range rows {
		if row != nil {
			result[row.Id] = strings.TrimSpace(row.Username)
		}
	}
	return result
}

func buildMyActivityFeedID(row myActivityFeedRow) string {
	nodePart := strings.TrimSpace(row.NodeCode)
	if nodePart == "" {
		nodePart = "-"
	}
	return fmt.Sprintf("%s:%s:%s:%d", row.EventType, row.RequirementID, nodePart, row.EventAt.UnixMilli())
}

func buildMyActivityActionText(row myActivityFeedRow) string {
	switch row.EventType {
	case "requirement_created":
		return "创建了需求"
	case "requirement_updated":
		return "更新了需求"
	case "node_completed":
		return "完成了节点"
	case "node_updated":
		return "更新了节点"
	default:
		return "有变动"
	}
}

func buildMyActivityStatusText(row myActivityFeedRow) string {
	switch row.EventType {
	case "requirement_created", "requirement_updated":
		return requirementStatusLabel(row.Status)
	case "node_completed", "node_updated":
		return lifecycleCardStatusText(requirementNodeStatusToLifecycle(row.Status))
	default:
		return ""
	}
}

func requirementStatusLabel(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "IN_PROGRESS", "ACTIVE":
		return "进行中"
	case "DONE", "COMPLETED":
		return "已完成"
	case "TERMINATED":
		return "已终止"
	case "PENDING":
		return "待开始"
	default:
		if status == "" {
			return ""
		}
		return status
	}
}
