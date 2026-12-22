package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// 个人推送（scope_type='user'）在仓库层的两条专用写入路径。
//
// 为什么不复用 CreateSubscription / DeleteSubscription：
//
//  1. 上限。每人最多 N 条是产品硬规则（REQ-3732 D2），必须在**同一个事务**里
//     "先锁后数再插"，否则两个并发请求各自数到 2 就都插进去，变成 4 条。
//     通用的 CreateSubscription 服务的是配置同步与管理员范围，没有这层。
//  2. 删除语义。通用 DeleteSubscription 是软删（enabled=false），而 enabled
//     同时又是用户"暂停/启用"的开关——对个人推送来说，软删的行与被用户暂停的行
//     在库里长得一模一样，既分不清该不该出现在"我的推送"列表里，也会让上限
//     计数说不清楚。个人订阅是用户自己的数据，删就是删干净。
var (
	// ErrWebhookUserSubscriptionLimit 个人推送数量已达上限。
	ErrWebhookUserSubscriptionLimit = errors.New("webhook: user subscription limit reached")
	// ErrWebhookNotUserScope 传进来的记录不是个人范围。
	ErrWebhookNotUserScope = errors.New("webhook: subscription is not user scoped")
)

// webhookUserLimitLockKey 每个用户一把事务级 advisory 锁。
// 用带前缀的字符串而不是裸 user id，避免与库里其它地方的 advisory 锁撞键。
func webhookUserLimitLockKey(userID string) string {
	return "webhook_user_limit:" + strings.TrimSpace(userID)
}

// CountUserSubscriptions 数某人现有的个人推送条数（不含已删除的，因为个人推送是硬删）。
func (r *GormWebhookRepository) CountUserSubscriptions(ctx context.Context, userID string) (int64, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, fmt.Errorf("webhook: user id is required")
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{}).
		Where("scope_type = ? AND scope_id = ?", WebhookScopeTypeUser, userID).
		Count(&count).Error
	return count, err
}

// CreateUserSubscription 建一条个人推送，并在同一事务内挡住并发超额。
//
// 锁的是"这个用户"这一把 advisory 锁而不是整张表：别的用户同时建订阅不受影响。
// pg_advisory_xact_lock 在事务结束时自动释放，不需要显式 unlock，也不会因为
// 中途返回错误而漏放。
func (r *GormWebhookRepository) CreateUserSubscription(ctx context.Context, rec WebhookSubscriptionRecord, maxPerUser int) (WebhookSubscriptionRecord, error) {
	userID := strings.TrimSpace(rec.ScopeID)
	if strings.TrimSpace(rec.ScopeType) != WebhookScopeTypeUser || userID == "" {
		return WebhookSubscriptionRecord{}, ErrWebhookNotUserScope
	}
	if maxPerUser <= 0 {
		return WebhookSubscriptionRecord{}, fmt.Errorf("webhook: max per user must be positive, got %d", maxPerUser)
	}
	applyWebhookSubscriptionCreateDefaults(&rec)

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// hashtextextended 把字符串键映射成 bigint，与 webhook_sqlx.go 里那处取号锁同一写法。
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, webhookUserLimitLockKey(userID)).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&WebhookSubscriptionRecord{}).
			Where("scope_type = ? AND scope_id = ?", WebhookScopeTypeUser, userID).
			Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(maxPerUser) {
			return ErrWebhookUserSubscriptionLimit
		}
		return tx.Create(&rec).Error
	})
	if err != nil {
		return WebhookSubscriptionRecord{}, err
	}
	return rec, nil
}

// DeleteUserSubscription 硬删一条个人推送及其投递记录。
//
// 顺序：attempts → deliveries → subscription。
// webhook_deliveries.subscription_id 是外键，先删子表否则违反约束；
// webhook_delivery_attempts.delivery_id 同理。
// 全程一个事务，删一半不会留下悬空记录。
func (r *GormWebhookRepository) DeleteUserSubscription(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("webhook: subscription id is required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rec WebhookSubscriptionRecord
		if err := tx.Where("id = ?", id).First(&rec).Error; err != nil {
			return err
		}
		if strings.TrimSpace(rec.ScopeType) != WebhookScopeTypeUser {
			// 非个人订阅走通用软删，别在这里硬删掉配置同步维护的行。
			return ErrWebhookNotUserScope
		}
		if err := tx.Exec(`DELETE FROM webhook_delivery_attempts WHERE delivery_id IN (
			SELECT id FROM webhook_deliveries WHERE subscription_id = ?)`, id).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM webhook_deliveries WHERE subscription_id = ?`, id).Error; err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM webhook_subscriptions WHERE id = ?`, id).Error
	})
}
