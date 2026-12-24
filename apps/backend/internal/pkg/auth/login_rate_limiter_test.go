package auth

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

func TestRedisLoginRateLimiterBlocksAndResets(t *testing.T) {
	mr := miniredis.RunT(t)
	rds := redis.MustNewRedis(redis.RedisConf{Host: mr.Addr(), Type: "node"})
	limiter := NewRedisLoginRateLimiter(rds, "shiphelm")

	ctx := context.Background()
	key := LocalLoginRateLimitKey("127.0.0.1", "Admin")

	for i := 0; i < 3; i++ {
		allowed, _, err := limiter.Check(ctx, key, 3)
		if err != nil || !allowed {
			t.Fatalf("attempt %d should be allowed: allowed=%v err=%v", i+1, allowed, err)
		}
		if err := limiter.RecordFailure(ctx, key, 60*time.Second); err != nil {
			t.Fatalf("RecordFailure %d: %v", i+1, err)
		}
	}

	allowed, retryAfter, err := limiter.Check(ctx, key, 3)
	if err != nil {
		t.Fatalf("Check after limit: %v", err)
	}
	if allowed {
		t.Fatal("expected rate limiter to block after reaching maxAttempts")
	}
	if retryAfter <= 0 {
		t.Fatalf("expected positive retryAfter, got %v", retryAfter)
	}

	if err := limiter.Reset(ctx, key); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	allowed, _, err = limiter.Check(ctx, key, 3)
	if err != nil || !allowed {
		t.Fatalf("expected allowed after Reset: allowed=%v err=%v", allowed, err)
	}
}
