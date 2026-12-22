package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// visibleNodeRefreshLast 记录每个需求上次刷新可见节点的时间戳（内存锁）。
var visibleNodeRefreshLast = make(map[string]int64)
var visibleNodeRefreshMu sync.Mutex

const visibleNodeRefreshCooldown = 60 * time.Second

// isNodeTerminal 判断节点状态是否为完成态（done/skipped/terminated）。
func isNodeTerminal(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	return s == "done" || s == "skipped" || s == "terminated"
}

// parseEnabledRequirementRoleKeys 从 requirements.extra 解析 lifecycle.enabledRoleKeys。
// extra 顶层是 {"lifecycle": {...}}。集合为空表示不启用角色过滤（兼容历史数据）。
func parseEnabledRequirementRoleKeys(extraRaw string) map[string]struct{} {
	enabled := make(map[string]struct{})
	extraRaw = strings.TrimSpace(extraRaw)
	if extraRaw == "" {
		return enabled
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal([]byte(extraRaw), &wrapper); err != nil {
		return enabled
	}
	lc, ok := wrapper[lifecycleExtraKey]
	if !ok {
		return enabled
	}
	var extra lifecycleRequirementExtra
	if err := json.Unmarshal(lc, &extra); err != nil {
		return enabled
	}
	for _, rk := range extra.EnabledRoleKeys {
		rk = strings.ToUpper(strings.TrimSpace(rk))
		if rk != "" {
			enabled[rk] = struct{}{}
		}
	}
	return enabled
}

func requirementNodeRoleVisible(roleKey string, enabledRoleKeys map[string]struct{}) bool {
	if len(enabledRoleKeys) == 0 {
		return true
	}
	_, ok := enabledRoleKeys[strings.ToUpper(strings.TrimSpace(roleKey))]
	return ok
}

// tryRefreshCurrentVisibleNode 带冷却检查的可见节点刷新。
// 用于列表页等补偿性场景：60s 内同个需求已刷新过则跳过，返回 false。
// 生命周期写操作后的主动刷新应直接调用 refreshCurrentVisibleNode。
func tryRefreshCurrentVisibleNode(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) bool {
	if !acquireRefreshLock(requirementID) {
		return false
	}
	refreshCurrentVisibleNode(ctx, svcCtx, requirementID)
	recordRefreshTime(requirementID)
	return true
}

// acquireRefreshLock 尝试获取刷新锁，60s 内已刷新过则返回 false。
func acquireRefreshLock(requirementID string) bool {
	now := time.Now().Unix()
	visibleNodeRefreshMu.Lock()
	defer visibleNodeRefreshMu.Unlock()
	if lastTs := visibleNodeRefreshLast[requirementID]; lastTs > 0 && now-lastTs < int64(visibleNodeRefreshCooldown.Seconds()) {
		return false
	}
	return true
}

// recordRefreshTime 记录本次刷新时间戳。
func recordRefreshTime(requirementID string) {
	visibleNodeRefreshMu.Lock()
	defer visibleNodeRefreshMu.Unlock()
	visibleNodeRefreshLast[requirementID] = time.Now().Unix()
}

// refreshCurrentVisibleNode 重新计算并更新需求的 current_visible_node_id 字段。
// 可见节点定义：排除完成态节点和 enabledRoleKeys 中不存在的角色节点后，
// 按 phase_order + sort_order 升序取第一个节点。
// 返回计算出的可见节点 ID（可能为空），调用方可据此同步内存行。
// 刷新成功后会更新内存冷却时间戳，防止列表页重复刷新。
func refreshCurrentVisibleNode(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) string {
	nodeID, err := refreshCurrentVisibleNodeInTx(ctx, svcCtx, requirementID)
	if err != nil {
		logx.WithContext(ctx).Errorf("refreshCurrentVisibleNode: %v", err)
	} else {
		recordRefreshTime(requirementID)
	}
	return nodeID
}

func refreshCurrentVisibleNodeInTx(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) (string, error) {
	if svcCtx.DefaultDB == nil {
		return "", nil
	}

	// 1. 查询需求的 extra 获取 enabledRoleKeys（extra 结构为 {"lifecycle": {...}}），
	// 同时保留当前投影。后续门禁查询或更新失败时返回原值，避免调用方将
	// current_visible_node_id 误清空后再写回数据库。
	var projection struct {
		ExtraRaw             sql.NullString `gorm:"column:extra"`
		CurrentVisibleNodeID sql.NullString `gorm:"column:current_visible_node_id"`
	}
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(
		"SELECT extra, current_visible_node_id FROM requirements WHERE id = ? AND deleted_at IS NULL",
		requirementID,
	).Scan(&projection).Error
	if err != nil {
		return "", err
	}
	existingVisibleNodeID := ""
	if projection.CurrentVisibleNodeID.Valid {
		existingVisibleNodeID = strings.TrimSpace(projection.CurrentVisibleNodeID.String)
	}

	enabledRoleKeys := parseEnabledRequirementRoleKeys(projection.ExtraRaw.String)

	// 2. 查询需求的所有节点（含 role_key），按 phase_order + sort_order 排序
	type nodeInfo struct {
		NodeID     string `db:"node_id"`
		NodeCode   string `db:"node_code"`
		Status     string `db:"status"`
		RoleKey    string `db:"role_key"`
		PhaseOrder int64  `db:"phase_order"`
		SortOrder  int64  `db:"sort_order"`
	}
	var nodes []nodeInfo
	err = svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT rn.id as node_id, rn.node_code, rn.status, r.role_key, rp.phase_order, rn.sort_order
		FROM requirement_nodes rn
		JOIN requirement_phases rp ON rp.id = rn.requirement_phase_id AND rp.deleted_at IS NULL
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL
		ORDER BY rp.phase_order ASC, rn.sort_order ASC
	`, requirementID).Scan(&nodes).Error
	if err != nil {
		logx.WithContext(ctx).Errorf("refreshCurrentVisibleNode: query nodes failed: %v", err)
		return existingVisibleNodeID, err
	}

	// A blocking review or unfinished quality review is projected after its completed parent.
	// Anchor current_visible_node_id to that parent until the review work item
	// is completed. Quality review affects this status projection without changing
	// its blocksNextNode flag or the permissions to operate subsequent nodes.
	blockingReviewNodes := make(map[string]struct{})
	var blockingRows []struct {
		NodeID string `gorm:"column:requirement_node_id"`
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT DISTINCT wi.requirement_node_id
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id::text AND rn.deleted_at IS NULL
		WHERE wi.requirement_id = ? AND wi.work_item_type = 'review' AND wi.deleted_at IS NULL
		  AND wi.status <> 'completed'
          AND `+legacyInfoReviewApplicableSQL("wi")+`
		  AND (
		    COALESCE((wi.extra #>> '{review,blocksNextNode}')::boolean, false) = true
		    OR wi.extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW'
		  )
		  AND LOWER(BTRIM(rn.status)) IN ('done', 'completed')
	`, requirementID).Scan(&blockingRows).Error; err != nil {
		// Fail closed: keep the previously persisted projection when the review
		// gate cannot be evaluated. Advancing here could skip information review.
		logx.WithContext(ctx).Errorf("refreshCurrentVisibleNode: query review gate failed: %v", err)
		return existingVisibleNodeID, err
	}
	for _, row := range blockingRows {
		blockingReviewNodes[strings.TrimSpace(row.NodeID)] = struct{}{}
	}

	// 3. 找到第一个可见节点
	var visibleNodeID string
	roleFilterActive := len(enabledRoleKeys) > 0
	var manual struct {
		DevelopmentFlow *lifecycleDevelopmentFlow `json:"developmentFlow"`
	}
	_, _ = parseExtraBucket(projection.ExtraRaw.String, &manual)
	for _, n := range nodes {
		if _, blocked := blockingReviewNodes[n.NodeID]; blocked {
			visibleNodeID = n.NodeID
			break
		}
		// 排除完成态
		if isNodeTerminal(n.Status) {
			continue
		}
		// enabledRoleKeys 为空时不启用角色过滤（兼容历史数据）
		if roleFilterActive && (manual.DevelopmentFlow == nil || n.NodeCode != manual.DevelopmentFlow.ManualCard) && !requirementNodeRoleVisible(n.RoleKey, enabledRoleKeys) {
			continue
		}
		visibleNodeID = n.NodeID
		break
	}

	// 4. 更新 requirements 表
	var nodeIDPtr *string
	if visibleNodeID != "" {
		nodeIDPtr = &visibleNodeID
	}
	err = svcCtx.DefaultDB.WithContext(ctx).Exec(
		"UPDATE requirements SET current_visible_node_id = ?, updated_at = NOW() WHERE id = ?",
		nodeIDPtr, requirementID,
	).Error
	if err != nil {
		logx.WithContext(ctx).Errorf("refreshCurrentVisibleNode: update failed: %v", err)
		return existingVisibleNodeID, err
	}

	logx.WithContext(ctx).Infof("refreshCurrentVisibleNode: req=%s visibleNode=%s", requirementID, visibleNodeID)
	return visibleNodeID, nil
}

// BatchRefreshCurrentVisibleNode 按需求 ID 列表批量刷新 current_visible_node_id。
// 用于迁移接口等全量刷新场景，不走冷却检查。
func BatchRefreshCurrentVisibleNode(ctx context.Context, svcCtx *svc.ServiceContext, requirementIDs []string) int {
	success := 0
	for _, reqID := range requirementIDs {
		refreshCurrentVisibleNode(ctx, svcCtx, reqID)
		success++
	}
	return success
}

// BatchTryRefreshCurrentVisibleNode 按需求 ID 列表批量尝试刷新 current_visible_node_id。
// 用于列表页等补偿性场景，受冷却检查保护，被锁占用的自动跳过。
func BatchTryRefreshCurrentVisibleNode(ctx context.Context, svcCtx *svc.ServiceContext, requirementIDs []string) int {
	success := 0
	for _, reqID := range requirementIDs {
		if tryRefreshCurrentVisibleNode(ctx, svcCtx, reqID) {
			success++
		}
	}
	return success
}
