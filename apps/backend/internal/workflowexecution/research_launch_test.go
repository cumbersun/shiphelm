// Launch tickets bind the current actor, workflow step and input revision.
// @owner Codrive
package workflowexecution

import (
	"context"
	"encoding/json"
	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"gorm.io/gorm"
	"sync"
	"testing"
	"time"
)

func TestResearchLaunchIsActorBoundAndRetryStable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&Instance{}, &Step{}); err != nil {
		t.Fatal(err)
	}
	graph := json.RawMessage(`{"nodes":[{"id":"research","type":"competitive-research","outputs":[{"id":"report","type":"FILE","required":true},{"id":"evidence-images","type":"FILE","required":true}]}],"edges":[]}`)
	if err = db.Create(&Instance{ID: "instance", WorkItemID: "task", Status: "ACTIVE"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&Step{ID: "step", InstanceID: "instance", NodeKey: "research", Status: "READY", InputRevision: 1}).Error; err != nil {
		t.Fatal(err)
	}
	cache := miniredis.RunT(t)
	store := NewRedisResearchLaunchStore(redis.New(cache.Addr()))
	rt := Runtime{Launches: store, DB: db, TaskID: "task", ActorID: "user-1", Publication: Publication{Graph: graph}, CheckWritable: func() error { return nil }}
	launch, err := rt.CreateResearchLaunch("instance", "step", 1)
	if err != nil {
		t.Fatal(err)
	}
	rt.ActorID = "user-2"
	if _, err = rt.RedeemResearchLaunch(launch.Ticket); err == nil {
		t.Fatal("another user redeemed ticket")
	}
	rt.ActorID = "user-1"
	first, err := rt.RedeemResearchLaunch(launch.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	second, err := rt.RedeemResearchLaunch(launch.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	if first.RedeemedAt == nil || second.RedeemedAt == nil || !first.RedeemedAt.Equal(*second.RedeemedAt) {
		t.Fatal("retry changed redemption time")
	}
	status, e := rt.ResearchLaunchStatus("instance", "step", launch.ID)
	if e != nil || status["status"] != "redeemed" {
		t.Fatalf("status=%v err=%v", status, e)
	}
	if first.BindingKey != second.BindingKey || first.StepID != "step" {
		t.Fatalf("unstable binding: %+v %+v", first, second)
	}
	db.Model(&Step{}).Where("id=?", "step").Update("input_revision", 2)
	if _, err = rt.RedeemResearchLaunch(launch.Ticket); err == nil {
		t.Fatal("stale revision accepted")
	}
}

func TestRedisLaunchExpiryAndFailure(t *testing.T) {
	cache := miniredis.RunT(t)
	store := NewRedisResearchLaunchStore(redis.New(cache.Addr()))
	ctx := context.Background()
	l := ResearchLaunch{ID: "id", TicketHash: researchHash("ticket"), UserID: "user", ExpiresAt: time.Now().Add(-time.Second)}
	if err := store.Create(ctx, l); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Redeem(ctx, l.ID, "user", l.TicketHash); err == nil {
		t.Fatal("expired credential accepted")
	}
	if _, err := store.ByID(ctx, l.ID); err != nil {
		t.Fatal("expired status not retained")
	}
	cache.FastForward(11 * time.Minute)
	if _, err := store.ByID(ctx, l.ID); err == nil {
		t.Fatal("expired state retained indefinitely")
	}
	var absent *RedisResearchLaunchStore
	if err := absent.Create(ctx, l); err == nil {
		t.Fatal("missing Redis failed open")
	}
	cache.SetError("unavailable")
	if _, err := store.ByID(ctx, l.ID); err == nil {
		t.Fatal("Redis failure ignored")
	}
}

func TestRedisLaunchConcurrentRedemptionKeepsTTL(t *testing.T) {
	cache := miniredis.RunT(t)
	store := NewRedisResearchLaunchStore(redis.New(cache.Addr()))
	ctx := context.Background()
	l := ResearchLaunch{ID: "concurrent", TicketHash: researchHash("ticket"), UserID: "user", ExpiresAt: time.Now().Add(5 * time.Minute)}
	if err := store.Create(ctx, l); err != nil {
		t.Fatal(err)
	}
	cache.FastForward(time.Minute)
	var wg sync.WaitGroup
	results := make(chan ResearchLaunch, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := store.Redeem(ctx, l.ID, l.UserID, l.TicketHash)
			if e != nil {
				t.Error(e)
				return
			}
			results <- v
		}()
	}
	wg.Wait()
	close(results)
	var stamp *time.Time
	for result := range results {
		if result.RedeemedAt == nil {
			t.Fatal("missing redemption")
		}
		if stamp != nil && !stamp.Equal(*result.RedeemedAt) {
			t.Fatal("concurrent redemption changed timestamp")
		}
		stamp = result.RedeemedAt
	}
	if got := cache.TTL(researchLaunchPrefix + "id:" + l.ID); got > 9*time.Minute {
		t.Fatal("retry extended TTL", got)
	}
	if _, e := store.Redeem(ctx, l.ID, "another", l.TicketHash); e == nil {
		t.Fatal("cross-user redemption accepted")
	}
	if cache.Exists(researchLaunchPrefix + "ticket:ticket") {
		t.Fatal("plaintext ticket stored")
	}
}
