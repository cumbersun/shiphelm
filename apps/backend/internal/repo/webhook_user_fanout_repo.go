package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 个人推送的扇出在仓库层的三件事：读游标、读 nexus_outbox、把结果写成投递。
//
// 为什么事件源是 nexus_outbox 而不是 webhook_events（R9 / 02-J1）：
// 老路径在业务事务里写 webhook_events，正按 DeprecatedRoutes 逐路由下线；
// **Agent（MCP）的写入只在新路径产事件**。挂在老路径上，AI 改的东西推不出去，
// 与本需求"补齐主动触发、让 AI 链路闭环"的立项动机直接相悖。
//
// 为什么扇出放 backend 而不是 event-consumer（A3 修正版）：可见性判定的代码在
// backend（EnsureRequirementReadable 那一套），event-consumer 是独立二进制导不进来。
// 两者同库，backend 直接按 id 扫 nexus_outbox 就行，零跨进程调用。

// WebhookFanoutLaneUser 个人扇出的游标行主键。
const WebhookFanoutLaneUser = "user"

// NexusOutboxRow 扇出要用到的 nexus_outbox 字段子集。
// 只取用得上的列：payload 是 jsonb，整行取回来在高峰期是实打实的内存开销。
type NexusOutboxRow struct {
	ID               int64           `gorm:"column:id"`
	EventID          string          `gorm:"column:event_id"`
	EventType        string          `gorm:"column:event_type"`
	AggregateType    string          `gorm:"column:aggregate_type"`
	AggregateID      string          `gorm:"column:aggregate_id"`
	ObjectType       string          `gorm:"column:object_type"`
	ObjectID         string          `gorm:"column:object_id"`
	AggregateVersion int64           `gorm:"column:aggregate_version"`
	ScopeType        string          `gorm:"column:scope_type"`
	ScopeID          string          `gorm:"column:scope_id"`
	Payload          json.RawMessage `gorm:"column:payload"`
	PayloadHash      string          `gorm:"column:payload_hash"`
	TraceID          string          `gorm:"column:trace_id"`
	CorrelationID    string          `gorm:"column:correlation_id"`
	OccurredAt       time.Time       `gorm:"column:occurred_at"`
	CreatedAt        time.Time       `gorm:"column:created_at"`
}

// WebhookFanoutPlan 一批扇出的落库计划：给哪些订阅、投哪些事件。
// FindPreviousObjectSnapshot 找同一对象**上一条**事件的快照（payload.payload），用作"变更前"。
//
// nexus_outbox 的快照只有变更后的值，没有 before。但 outbox 记录了对象的每一次变更，
// 所以上一条事件的快照就是这次变更前的样子（实测 bug 状态链 suspended←reopened←resolved←handling
// 严丝合缝）。对象的第一条事件查不到，返回 ok=false，调用方就不写 changes——不编。
func (r *GormWebhookRepository) FindPreviousObjectSnapshot(ctx context.Context, objectType, objectID string, beforeID int64) (json.RawMessage, bool, error) {
	var raw sql.NullString
	err := r.db.WithContext(ctx).Raw(`
		SELECT (payload->'payload')::text
		FROM nexus_outbox
		WHERE object_type = ? AND object_id = ? AND id < ?
		ORDER BY id DESC
		LIMIT 1`, strings.TrimSpace(objectType), strings.TrimSpace(objectID), beforeID).Scan(&raw).Error
	if err != nil {
		return nil, false, err
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" || raw.String == "null" {
		return nil, false, nil
	}
	return json.RawMessage(raw.String), true, nil
}

// WebhookFanoutOutcomeIdle 空转轮次的结果标记；RecordUserFanoutRun 对它只刷心跳不覆盖结果。
const WebhookFanoutOutcomeIdle = "idle_no_new_events"

type WebhookFanoutPlan struct {
	// SkipSummary 这一批里"有人订阅了却没生成投递"的行为什么被跳过，形如
	// "audience_empty:bug.updated=1". 空串 = 没有跳过。
	// 存在的理由：扇出丢一行是静默的——没有报错、游标照常推进、投递记录里什么都没有。
	// 2026-09-15 实测 bug.updated 稳定被丢，排查时唯一的证据是"什么都没有"，只能推理。
	// 把跳过原因写进 last_outcome，下次十秒定位。
	SkipSummary string
	// LastOffsetID 这一批读到的最大 nexus_outbox.id，落库后游标推进到这里。
	LastOffsetID int64
	// Items 要生成的投递。同一条事件可能命中多条订阅，各算一项。
	Items []WebhookFanoutItem
}

// WebhookFanoutItem 一条事件 → 一条订阅的投递。
type WebhookFanoutItem struct {
	Row            NexusOutboxRow
	SubscriptionID string
}

// ReadUserFanoutOffset 读个人扇出游标。行不存在时按 0 处理并补上，
// 迁移脚本已经把它初始化成 MAX(nexus_outbox.id) 了，这里只是防御。
func (r *GormWebhookRepository) ReadUserFanoutOffset(ctx context.Context) (int64, error) {
	// 必须把"这一行不存在"和"这一行的值是 0"分开。
	//
	// GORM 的 Scan 查不到行时既不报错也不改变目标变量，于是缺行会被读成 offset=0，
	// 而 offset=0 的含义是"从 nexus_outbox 最早的一条开始扇出"——生产上那是几个月前的历史事件。
	// 迁移脚本第 5 步专门把这一行初始化成 MAX(id) 就是为了避免这件事；
	// 脚本漏跑 / 跑错 schema / 这一行被清掉时，代码不能当作 0 继续往下走。
	var offsets []int64
	if err := r.db.WithContext(ctx).
		Table("webhook_fanout_offsets").
		Select("offset_id").
		Where("lane = ?", WebhookFanoutLaneUser).
		Scan(&offsets).Error; err != nil {
		return 0, err
	}
	if len(offsets) == 0 {
		return 0, errWebhookFanoutOffsetMissing
	}
	return offsets[0], nil
}

// ListOutboxAfter 按 id 升序读 offset 之后的事件。
//
// 只读 status 已经产出的行：event-consumer 写入后即为 pending，投递给 Nexus 之后
// 变 completed。两种状态的 payload 都已完整，个人推送不依赖 Nexus 投没投成功，
// 所以两种都要——只认 completed 会让 Nexus 挂掉时个人推送跟着停。
func (r *GormWebhookRepository) ListOutboxAfter(ctx context.Context, afterID int64, limit int) ([]NexusOutboxRow, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows []NexusOutboxRow
	err := r.db.WithContext(ctx).
		Table("nexus_outbox").
		Select("id, event_id, event_type, aggregate_type, aggregate_id, object_type, object_id, aggregate_version, scope_type, scope_id, payload, payload_hash, trace_id, correlation_id, occurred_at, created_at").
		Where("id > ?", afterID).
		Order("id ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// ListEnabledUserSubscriptions 列出所有在生效的个人订阅。
// 被用户暂停（enabled=false）与被系统自动暂停（paused_by_system）的都排除在外。
func (r *GormWebhookRepository) ListEnabledUserSubscriptions(ctx context.Context) ([]WebhookSubscriptionRecord, error) {
	var items []WebhookSubscriptionRecord
	err := r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{}).
		Where("scope_type = ? AND enabled = ? AND paused_by_system = ?", WebhookScopeTypeUser, true, false).
		Order("created_at ASC").
		Find(&items).Error
	return items, err
}

// CommitUserFanout 把一批扇出结果落库并推进游标，全程一个事务。
//
// 三个必须成立的点：
//  1. **游标乐观锁**：落库前重新锁住游标行，确认它还等于我们读的那个值。
//     不等说明另一个实例已经处理过这段，本批整个作废——宁可重算一轮，
//     也不能让同一条事件被两个实例各投一次。
//  2. **事件行带 status='dispatched' + lane='user'**：让老的 DispatchPendingEvents
//     跳过这些行。老循环只捡 status='pending'，这是第一层隔离；
//     第二层是它的 subscriptionScopeMatchesCached 对 scope_type='user' 落 default→false。
//     两层都在，删掉任何一层都还有兜底（守卫单测钉住这一点）。
//  3. **幂等**：webhook_events.event_id 唯一、webhook_deliveries (subscription_id, event_id)
//     唯一，都用 ON CONFLICT DO NOTHING。重跑同一段 offset 不会重复投递。
func (r *GormWebhookRepository) CommitUserFanout(ctx context.Context, expectedOffset int64, plan WebhookFanoutPlan) (int, error) {
	if plan.LastOffsetID <= expectedOffset {
		return 0, nil
	}
	created := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var currents []int64
		if err := tx.Raw(
			`SELECT offset_id FROM webhook_fanout_offsets WHERE lane = ? FOR UPDATE`,
			WebhookFanoutLaneUser,
		).Scan(&currents).Error; err != nil {
			return err
		}
		// 同上：缺行会被 Scan 读成 0，正好等于 expectedOffset=0 而蒙混过关，
		// 接着 UPDATE 影响 0 行也不报错——结果是投递照发、游标永不推进。
		if len(currents) == 0 {
			return errWebhookFanoutOffsetMissing
		}
		if currents[0] != expectedOffset {
			return errWebhookFanoutOffsetMoved
		}
		now := time.Now().UTC()
		for _, item := range plan.Items {
			if err := insertUserFanoutEvent(tx, item.Row, now); err != nil {
				return err
			}
			inserted, err := insertUserFanoutDelivery(tx, item, now)
			if err != nil {
				return err
			}
			if inserted {
				created++
			}
		}
		return tx.Exec(
			`UPDATE webhook_fanout_offsets SET offset_id = ?, updated_at = ? WHERE lane = ?`,
			plan.LastOffsetID, now, WebhookFanoutLaneUser,
		).Error
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}

// AdvanceUserFanoutOffset 无人订阅、或这一批一条都没命中时，只推进游标。
// 没有订阅者时扇出应当是零成本的，不能让游标停在原地反复重扫同一段。
func (r *GormWebhookRepository) AdvanceUserFanoutOffset(ctx context.Context, expectedOffset, newOffset int64) error {
	if newOffset <= expectedOffset {
		return nil
	}
	result := r.db.WithContext(ctx).Exec(
		`UPDATE webhook_fanout_offsets SET offset_id = ?, updated_at = ? WHERE lane = ? AND offset_id = ?`,
		newOffset, time.Now().UTC(), WebhookFanoutLaneUser, expectedOffset,
	)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		// 没命中：要么别的实例抢先推进了（pre 与 prod 同库，两套 worker 常态竞争），
		// 要么这一行根本不在。两种都不能当成"推进成功"——那会让调用方把本批记成已处理。
		return errWebhookFanoutOffsetMoved
	}
	return nil
}

func insertUserFanoutEvent(tx *gorm.DB, row NexusOutboxRow, now time.Time) error {
	payload := row.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	occurredAt := row.OccurredAt
	if occurredAt.IsZero() {
		occurredAt = row.CreatedAt
	}
	if occurredAt.IsZero() {
		occurredAt = now
	}
	// payload 必须**按字符串传并显式 ::jsonb 强转**。
	//
	// 2026-09-15 踩过：直接把 []byte 绑到 jsonb 参数上，在简单协议（本地探针用的
	// 扩展协议没事、线上那套连接参数用的是简单协议）下会被渲染成 bytea 的
	// \x7b22… 十六进制字面量，Postgres 拿它当 json 解析直接报
	// 22P02 invalid input syntax for type json，整个事务回滚——
	// 表现就是扇出游标停着不动、一条投递都不产生、而且悄无声息。
	// 仓库里其它地方往 jsonb 塞值也一律是 ::jsonb 显式强转，这里跟齐。
	return tx.Exec(`
		INSERT INTO webhook_events
			(event_id, event_type, aggregate_type, aggregate_id, object_type, object_id,
			 aggregate_version, scope_type, scope_id, payload, payload_hash, actor_user_id,
			 status, lane, trace_id, correlation_id, occurred_at, available_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, '', ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (event_id) DO NOTHING`,
		row.EventID, row.EventType, row.AggregateType, row.AggregateID, row.ObjectType, row.ObjectID,
		row.AggregateVersion, row.ScopeType, row.ScopeID, string(payload), row.PayloadHash,
		WebhookEventDispatched, WebhookLaneUser, row.TraceID, row.CorrelationID,
		occurredAt, now, now,
	).Error
}

func insertUserFanoutDelivery(tx *gorm.DB, item WebhookFanoutItem, now time.Time) (bool, error) {
	result := tx.Exec(`
		INSERT INTO webhook_deliveries
			(id, subscription_id, event_id, event_type, object_type, object_id, status,
			 attempt_count, next_attempt_at, trace_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)
		ON CONFLICT (subscription_id, event_id) DO NOTHING`,
		uuid.NewString(), item.SubscriptionID, item.Row.EventID, item.Row.EventType,
		item.Row.ObjectType, item.Row.ObjectID, WebhookDeliveryPending,
		now, item.Row.TraceID, now, now,
	)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// errWebhookFanoutOffsetMissing 游标行不存在——迁移脚本的第 5 步没生效。
// 单独一个哨兵是因为处置方式完全不同：offset moved 可以忽略等下一轮，
// 这个必须停下来喊人，继续跑就会把历史事件当新事件推给所有订阅者。
var errWebhookFanoutOffsetMissing = fmt.Errorf("webhook fanout: webhook_fanout_offsets 缺少 lane='user' 这一行，请确认 add_webhook_user_subscriptions.sql 已在本库执行")

// IsWebhookFanoutOffsetMissing 判断是不是"游标行不存在"。
func IsWebhookFanoutOffsetMissing(err error) bool {
	return errors.Is(err, errWebhookFanoutOffsetMissing)
}

// errWebhookFanoutOffsetMoved 游标被别的实例推进了，本批作废。
var errWebhookFanoutOffsetMoved = fmt.Errorf("webhook fanout: offset moved by another worker")

// IsWebhookFanoutOffsetMoved 判断是不是"游标被别人动了"这种可忽略的竞争。
func IsWebhookFanoutOffsetMoved(err error) bool {
	return err != nil && strings.Contains(err.Error(), "offset moved by another worker")
}

// RecordUserFanoutRun 记一轮扇出的结果到游标行。
//
// 为什么写进表而不是只打日志：日志不是所有人都有权限看（2026-09-15 定位这个循环
// 停摆时，日志接口完全取不到数据，硬生生靠推理排查了一个多小时）。
// 游标行本来就要更新，顺手带上"跑没跑、做了什么、错在哪"，
// 任何人一条 SQL 就能回答，代价是每轮多写三个字段。
//
// **刻意不参与事务**：它是观测数据，失败了也不能反过来影响扇出本身；
// 而且扇出失败时的事务已经回滚，只能在事务外补记。
func (r *GormWebhookRepository) RecordUserFanoutRun(ctx context.Context, outcome string, runErr error) {
	// 空转不覆盖上一轮的结果：循环每 N 秒跑一次，绝大多数轮次都是"没新事件"，
	// 若照写，一次 committed/advanced_no_match 的记录十秒后就被 idle 冲掉，
	// 排查"那批为什么没投"时只剩一个 idle。空转只刷 last_run_at 证明活着。
	if outcome == WebhookFanoutOutcomeIdle && runErr == nil {
		_ = r.db.WithContext(ctx).Exec(
			`UPDATE webhook_fanout_offsets SET last_run_at = ? WHERE lane = ?`,
			time.Now().UTC(), WebhookFanoutLaneUser,
		).Error
		return
	}
	message := ""
	if runErr != nil {
		message = runErr.Error()
		if len(message) > 500 {
			message = message[:500]
		}
	}
	_ = r.db.WithContext(ctx).Exec(
		`UPDATE webhook_fanout_offsets SET last_run_at = ?, last_outcome = ?, last_error = ? WHERE lane = ?`,
		time.Now().UTC(), outcome, message, WebhookFanoutLaneUser,
	).Error
}

// ResumeUserSubscription 解除自动暂停：清零连续失败计数、去掉暂停标记。
//
// 只对个人订阅开放。恢复即清零而不是"减一"——用户既然说修好了，
// 就该给一整轮完整的重试机会，否则改对地址之后还剩一次失败就又被停掉。
func (r *GormWebhookRepository) ResumeUserSubscription(ctx context.Context, id string) (WebhookSubscriptionRecord, error) {
	id = strings.TrimSpace(id)
	var rec WebhookSubscriptionRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", id).First(&rec).Error; err != nil {
			return err
		}
		if strings.TrimSpace(rec.ScopeType) != WebhookScopeTypeUser {
			return ErrWebhookNotUserScope
		}
		rec.ConsecutiveFailures = 0
		rec.PausedBySystem = false
		rec.PausedReason = ""
		rec.Enabled = true
		rec.UpdatedAt = time.Now().UTC()
		return tx.Save(&rec).Error
	})
	return rec, err
}
