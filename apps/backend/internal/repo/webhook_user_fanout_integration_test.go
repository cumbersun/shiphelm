package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 扇出落库的集成测试。
//
// 三件必须连真库才测得出来的事：
//  1. 幂等——同一条 (subscription_id, event_id) 重跑不会产生第二条投递（靠唯一约束 + ON CONFLICT）；
//  2. 游标乐观锁——别的实例动过游标时本批整个作废，不会重复投递；
//  3. 写进去的事件行确实是 status='dispatched' + lane='user'，老循环捡不走。
//
// 同样默认跳过，给 CODRIVE_PG_DSN 才跑。
func TestCommitUserFanoutIsIdempotentAndGuardsOffset(t *testing.T) {
	dsn := os.Getenv("CODRIVE_PG_DSN")
	if dsn == "" {
		t.Skip("未设置 CODRIVE_PG_DSN，跳过需要真实 Postgres 的扇出测试")
	}
	// **必须用简单协议**（PreferSimpleProtocol: true）。
	//
	// 2026-09-15 的教训：本测试原先用默认的扩展协议，参数是按二进制单独发的，
	// 于是把 []byte 绑到 jsonb 上也能过；而线上那套连接用的是简单协议，
	// 参数会被渲染成 SQL 字面量，[]byte 变成 bytea 的 \x7b22… 十六进制串，
	// Postgres 拿它当 json 解析直接 22P02。测试全绿、线上整条链路静默停摆。
	//
	// 测试的连接参数必须与生产同款，否则测的不是同一件事。
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("连库失败：%v", err)
	}
	repository := NewWebhookRepository(db).(*GormWebhookRepository)
	ctx := context.Background()

	userID := "itest-" + uuid.NewString()
	sub := WebhookSubscriptionRecord{
		Name: "fanout-itest", ScopeType: WebhookScopeTypeUser, ScopeID: userID,
		Preset: WebhookPresetCustom,
		URL:    "https://receiver.example.com/codrive-hook/" + uuid.NewString(),
		Events: []byte(`["requirement.updated"]`), Filters: []byte(`{}`),
		Headers: []byte(`{}`), PayloadTemplate: []byte(`{}`), Enabled: true,
	}
	created, err := repository.CreateUserSubscription(ctx, sub, 3)
	if err != nil {
		t.Fatalf("建订阅失败：%v", err)
	}
	eventID := uuid.NewString()
	t.Cleanup(func() {
		db.Exec(`DELETE FROM webhook_delivery_attempts WHERE delivery_id IN (SELECT id FROM webhook_deliveries WHERE subscription_id = ?)`, created.ID)
		db.Exec(`DELETE FROM webhook_deliveries WHERE subscription_id = ?`, created.ID)
		db.Exec(`DELETE FROM webhook_subscriptions WHERE id = ?`, created.ID)
		db.Exec(`DELETE FROM webhook_events WHERE event_id = ?`, eventID)
	})

	// 记下当前游标，测完还原，别把真实扇出进度搅乱。
	baseOffset, err := repository.ReadUserFanoutOffset(ctx)
	if err != nil {
		t.Fatalf("读游标失败：%v", err)
	}
	t.Cleanup(func() {
		db.Exec(`UPDATE webhook_fanout_offsets SET offset_id = ? WHERE lane = ?`, baseOffset, WebhookFanoutLaneUser)
	})

	row := NexusOutboxRow{
		ID: baseOffset + 1, EventID: eventID, EventType: "requirement.updated",
		AggregateType: "requirement", AggregateID: "req-itest",
		ObjectType: "requirement", ObjectID: "req-itest",
		ScopeType: "project", ScopeID: "proj-itest",
		Payload: []byte(`{"id":"req-itest"}`), OccurredAt: time.Now().UTC(), CreatedAt: time.Now().UTC(),
	}
	plan := WebhookFanoutPlan{
		LastOffsetID: row.ID,
		Items:        []WebhookFanoutItem{{Row: row, SubscriptionID: created.ID}},
	}

	createdCount, err := repository.CommitUserFanout(ctx, baseOffset, plan)
	if err != nil {
		t.Fatalf("首次落库失败：%v", err)
	}
	if createdCount != 1 {
		t.Fatalf("首次应生成 1 条投递，实际 %d", createdCount)
	}

	// 事件行必须是 dispatched + user 泳道，否则老循环会把它捡走。
	var status, lane string
	db.Raw(`SELECT status, lane FROM webhook_events WHERE event_id = ?`, eventID).Row().Scan(&status, &lane)
	if status != WebhookEventDispatched || lane != WebhookLaneUser {
		t.Fatalf("事件行应为 status=dispatched lane=user，实际 status=%q lane=%q", status, lane)
	}

	// 幂等：把游标退回去重跑同一批，不该产生第二条投递。
	db.Exec(`UPDATE webhook_fanout_offsets SET offset_id = ? WHERE lane = ?`, baseOffset, WebhookFanoutLaneUser)
	againCount, err := repository.CommitUserFanout(ctx, baseOffset, plan)
	if err != nil {
		t.Fatalf("重跑失败：%v", err)
	}
	if againCount != 0 {
		t.Fatalf("重跑同一批应当一条都不新增（幂等），实际新增 %d", againCount)
	}
	var deliveries int64
	db.Raw(`SELECT count(*) FROM webhook_deliveries WHERE subscription_id = ?`, created.ID).Scan(&deliveries)
	if deliveries != 1 {
		t.Fatalf("投递记录应当只有 1 条，实际 %d —— 幂等被击穿", deliveries)
	}

	// 游标乐观锁：传一个过期的 expectedOffset，必须整批作废。
	_, err = repository.CommitUserFanout(ctx, baseOffset-999, WebhookFanoutPlan{
		LastOffsetID: row.ID + 1,
		Items:        []WebhookFanoutItem{{Row: row, SubscriptionID: created.ID}},
	})
	if err == nil || !IsWebhookFanoutOffsetMoved(err) {
		t.Fatalf("游标已被别人推进时应当作废本批，实际 err=%v", err)
	}
}
