package repo

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 个人推送上限的并发测试。
//
// 为什么必须连真库：上限靠 pg_advisory_xact_lock + 同事务内 COUNT 保证，
// 这是**数据库行为**。sqlmock 或内存 fake 测不出来——它们不会真的串行化两个事务，
// 单测全绿而生产上两个并发请求各数到 2、各插一条，变成 4 条。
//
// 默认跳过；要跑就给 DSN：
//
//	CODRIVE_PG_DSN='host=... user=... password=... dbname=... sslmode=disable' \
//	  go test ./internal/repo/ -run TestCreateUserSubscriptionConcurrentLimit -v
func TestCreateUserSubscriptionConcurrentLimit(t *testing.T) {
	dsn := os.Getenv("CODRIVE_PG_DSN")
	if dsn == "" {
		t.Skip("未设置 CODRIVE_PG_DSN，跳过需要真实 Postgres 的并发测试")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("连库失败：%v", err)
	}
	repository := NewWebhookRepository(db).(*GormWebhookRepository)
	ctx := context.Background()

	userID := "itest-" + uuid.NewString()
	t.Cleanup(func() {
		db.Exec(`DELETE FROM webhook_deliveries WHERE subscription_id IN (SELECT id FROM webhook_subscriptions WHERE scope_type = ? AND scope_id = ?)`, WebhookScopeTypeUser, userID)
		db.Exec(`DELETE FROM webhook_subscriptions WHERE scope_type = ? AND scope_id = ?`, WebhookScopeTypeUser, userID)
	})

	const maxPerUser = 3
	newRecord := func(name string) WebhookSubscriptionRecord {
		return WebhookSubscriptionRecord{
			Name:            name,
			ScopeType:       WebhookScopeTypeUser,
			ScopeID:         userID,
			Preset:          WebhookPresetCustom,
			URL:             "https://receiver.example.com/codrive-hook/" + uuid.NewString(),
			Events:          []byte(`["bug.created"]`),
			Filters:         []byte(`{}`),
			Headers:         []byte(`{}`),
			PayloadTemplate: []byte(`{}`),
			Enabled:         true,
		}
	}

	// 先建满 2 条，再让两个 goroutine 同时抢第 3 个名额。
	for i := 0; i < maxPerUser-1; i++ {
		if _, err := repository.CreateUserSubscription(ctx, newRecord("seed"), maxPerUser); err != nil {
			t.Fatalf("预置第 %d 条失败：%v", i+1, err)
		}
	}

	var wg sync.WaitGroup
	results := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start // 尽量让两个事务同时进入
			_, results[idx] = repository.CreateUserSubscription(ctx, newRecord("race"), maxPerUser)
		}(i)
	}
	close(start)
	wg.Wait()

	succeeded := 0
	for _, err := range results {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("两个并发请求抢最后一个名额，应当只成功 1 个，实际成功 %d 个：%v", succeeded, results)
	}

	count, err := repository.CountUserSubscriptions(ctx, userID)
	if err != nil {
		t.Fatalf("计数失败：%v", err)
	}
	if count != maxPerUser {
		t.Fatalf("最终条数应为 %d，实际 %d —— 上限被并发击穿", maxPerUser, count)
	}

	// 第 4 条必须被明确拒绝。
	if _, err := repository.CreateUserSubscription(ctx, newRecord("overflow"), maxPerUser); err == nil {
		t.Fatal("已达上限还能建第 4 条")
	}

	// 删掉一条就该腾出名额（硬删语义）。
	var anyID string
	db.Raw(`SELECT id FROM webhook_subscriptions WHERE scope_type = ? AND scope_id = ? LIMIT 1`, WebhookScopeTypeUser, userID).Scan(&anyID)
	if err := repository.DeleteUserSubscription(ctx, anyID); err != nil {
		t.Fatalf("删除失败：%v", err)
	}
	if _, err := repository.CreateUserSubscription(ctx, newRecord("after-delete"), maxPerUser); err != nil {
		t.Fatalf("删掉一条之后应当能再建：%v", err)
	}
}
