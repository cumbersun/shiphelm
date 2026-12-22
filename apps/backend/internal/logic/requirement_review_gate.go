package logic

// 业务含义：
//
// "信息审查 + 质量审查" 这一对 review 节点按需求级组合完成时，在活动流里
// 发一条"需求状态 设计中 → <下一中间阶段>"的事件。两点不变量：
//
//  1. 单独的"信息审查完成"或"质量审查完成"本身不再产生任何活动事件；
//     需求设计节点也保持原有通用节点完成事件，不参与这条边沿。
//  2. "需求状态 设计中 → 已完成"留给 autoCompleteRequirementWhenAllCardsDone
//     独占收口，这里不抢。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// requirementReviewGateTransitionKey 用"本轮评审锚点节点的完成版本"
// （锚点节点 id + 该节点本轮的完成时间戳，哈希成定长串）标识一次真实转换：
// 节点做完、等评审的那一轮。
//
// 为什么不直接用 requirementID 去重：Mongo activity_events 在 dedupe_key 上有唯一
// 索引，Insert 把重复键当成功吞掉。若 key 只由 requirementID 决定，需求回滚后
// 重新完成同一段流程时，第二条合法边沿（设计中 → 待评审）会与第一条撞 key，
// 事件被静默丢弃 —— 表现就是"第一次完成有动态，回滚后再次完成没有动态"。
//
// 为什么不直接用完成时刻：info review / quality review 两条完成路径共用同一个
// 锚点节点时才属于同一次转换，用节点版本才能让它们稳定落回同一个 key 上，
// 由 outbox 兜住并发重发；回滚重开节点后时间戳变化，又能合法地再发一条。
func requirementReviewGateTransitionKey(anchorNodeID string, anchorCompletedAt time.Time) string {
	anchorNodeID = strings.TrimSpace(anchorNodeID)
	if anchorNodeID == "" || anchorCompletedAt.IsZero() {
		return ""
	}
	sum := sha256.Sum256([]byte(anchorNodeID + "@" + anchorCompletedAt.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(sum[:8])
}

// loadRequirementReviewGateTransitionKey 读取评审工项锚点节点本轮的完成版本。
// 拿不到（工项没有锚点节点、节点已删除、节点没有时间戳）时退回"评审工项 + 本次完成时刻"，
// 保证同一次转换内稳定、跨轮次不重复。
func loadRequirementReviewGateTransitionKey(ctx context.Context, db *gorm.DB, reviewWorkItemID string, occurredAt time.Time) string {
	reviewWorkItemID = strings.TrimSpace(reviewWorkItemID)
	if db != nil && reviewWorkItemID != "" {
		var row struct {
			NodeID   string       `gorm:"column:node_id"`
			AnchorAt sql.NullTime `gorm:"column:anchor_at"`
		}
		// requirement_nodes.id 是 uuid，work_items.requirement_node_id 是 varchar，
		// 必须显式转换（且只能转左边，避免脏值转 uuid 报错）。
		err := db.WithContext(ctx).Raw(`
			SELECT n.id AS node_id, COALESCE(n.completed_at, n.updated_at) AS anchor_at
			FROM work_items q
			JOIN requirement_nodes n ON n.id::text = q.requirement_node_id AND n.deleted_at IS NULL
			WHERE q.id = ? AND q.work_item_type = 'review' AND q.deleted_at IS NULL
		`, reviewWorkItemID).Scan(&row).Error
		if err != nil {
			logx.WithContext(ctx).Errorf("review gate transition key: load anchor node failed, reviewWorkItem=%s, err=%v", reviewWorkItemID, err)
		} else if key := requirementReviewGateTransitionKey(row.NodeID, row.AnchorAt.Time); key != "" {
			return key
		}
	}
	return requirementReviewGateTransitionKey(reviewWorkItemID, occurredAt)
}

// requirementReviewGateOperationID 把一次"设计中 → 下一中间阶段"的边沿合并到
// 一个稳定的 OperationID 上：同一次转换里的 info review / quality review 完成路径
// 共享同一个 ID，outbox 天然去重；不同轮次的转换拿到不同 ID，互不吞并。
// 长度必须收敛在 outbox.operation_id 上限内，否则会被 normalizeActivityOperationID 丢弃。
func requirementReviewGateOperationID(requirementID, transitionKey string) string {
	operationID := "requirement_review_gate:" + strings.TrimSpace(requirementID)
	if key := strings.TrimSpace(transitionKey); key != "" {
		operationID += ":" + key
	}
	return operationID
}

// shouldEmitRequirementReviewGateTransition 边沿判定：完成前需求状态是"设计中"、
// 完成后不再是"设计中"，且最终态不能是"已完成"（完成态由需求收口路径独占）。
func shouldEmitRequirementReviewGateTransition(before, after string) bool {
	if strings.TrimSpace(before) != "设计中" {
		return false
	}
	after = strings.TrimSpace(after)
	if after == "" || after == "设计中" || after == "已完成" {
		return false
	}
	return true
}

// enqueueRequirementReviewGateStatusEvent 在边沿成立的瞬间发一条
// requirement_status_changed 活动事件。
// 事件按"转换"去重：OperationID 和 DedupeKey 都由 requirementID + 转换身份组成，
// 同一次转换里的 info review / quality review 完成路径共享同一个事件 ID，
// 重复触发由 outbox 兜底；不同轮次（回滚后重新完成）拿到不同 ID，不会被吞。
func enqueueRequirementReviewGateStatusEvent(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, transitionKey, before, after string, occurredAt time.Time, actorUserID ...string) error {
	requirementID = strings.TrimSpace(requirementID)
	if !shouldEmitRequirementReviewGateTransition(before, after) {
		return nil
	}
	operationID := requirementReviewGateOperationID(requirementID, transitionKey)
	actor := activityActorFromContext(ctx)
	if len(actorUserID) > 0 && strings.TrimSpace(actorUserID[0]) != "" {
		actor = ActivityEventActorInput{Type: activityActorUser, UserID: strings.TrimSpace(actorUserID[0])}
	}
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: "requirement_status_changed", ActionType: "status_flow",
		Actor: actor, OccurredAt: nonZeroActivityTime(occurredAt), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{
				Field: "status", Label: "状态",
				OldValue: emptyActivityStringAsNil(before),
				NewValue: emptyActivityStringAsNil(after),
			}},
			DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"},
		},
		OperationID: operationID,
		DedupeKey:   activityDedupeKey(operationID, "requirement", requirementID, "requirement_status_changed", ""),
	})
}