package aipermits

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Real Redis validates Lua atomicity and Redis TIME/expiry semantics. No Docker,
// shared credentials or shared Redis are used; the process has only a Unix socket.
func isolatedRedis(t *testing.T) *redis.Client {
	t.Helper()
	bin, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server not installed; Redis integration test unavailable")
	}
	dir, err := os.MkdirTemp("", "ai-permits-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "r.sock")
	cmd := exec.Command(bin, "--port", "0", "--unixsocket", socket, "--save", "", "--appendonly", "no")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	client := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, MaxRetries: -1, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for client.Ping(ctx).Err() != nil {
		select {
		case <-ctx.Done():
			t.Fatal("isolated Redis did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	return client
}

func TestRedisPermitsAcrossNodes(t *testing.T) {
	client := isolatedRedis(t)
	ctx := context.Background()
	for _, limit := range []int{1, 3, 5} {
		t.Run(string(rune('0'+limit)), func(t *testing.T) {
			key := "permits:" + t.Name()
			var mu sync.Mutex
			var releases []func(context.Context) error
			var wg sync.WaitGroup
			for node := 0; node < 3; node++ {
				options := *client.Options()
				other := redis.NewClient(&options)
				t.Cleanup(func() { _ = other.Close() })
				limiter, err := New(other, key, limit)
				if err != nil {
					t.Fatal(err)
				}
				for n := 0; n < 10; n++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						release, got, err := limiter.TryAcquire(ctx)
						if err != nil {
							t.Error(err)
							return
						}
						if got {
							mu.Lock()
							releases = append(releases, release)
							mu.Unlock()
						}
					}()
				}
			}
			wg.Wait()
			if len(releases) != limit {
				t.Fatalf("acquired=%d limit=%d", len(releases), limit)
			}
			if count := client.ZCard(ctx, key).Val(); count != int64(limit) {
				t.Fatalf("Redis count=%d", count)
			}
			limiter, _ := New(client, key, limit)
			if err := releases[0](ctx); err != nil {
				t.Fatal(err)
			}
			replacement, got, err := limiter.TryAcquire(ctx)
			if err != nil || !got {
				t.Fatalf("queued request cannot acquire after release: %v", err)
			}
			if err := releases[0](ctx); err != nil {
				t.Fatal(err)
			}
			if client.ZCard(ctx, key).Val() != int64(limit) {
				t.Fatal("old release removed replacement")
			}
			for _, release := range releases {
				if err := release(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if err := replacement(ctx); err != nil {
				t.Fatal(err)
			}
			if client.Exists(ctx, key).Val() != 0 {
				t.Fatal("empty permit set not removed")
			}
		})
	}
}

func TestRedisPermitsExpireWithoutRenewal(t *testing.T) {
	client := isolatedRedis(t)
	ctx := context.Background()
	limiter, _ := New(client, "permits", 2)
	release, got, err := limiter.TryAcquire(ctx)
	if err != nil || !got {
		t.Fatal(err)
	}
	members := client.ZRangeWithScores(ctx, "permits", 0, -1).Val()
	if len(members) != 1 {
		t.Fatal("missing permit")
	}
	member := members[0]
	now := client.Time(ctx).Val()
	remaining := time.UnixMilli(int64(member.Score)).Sub(now)
	if remaining < 105*time.Second || remaining > LeaseDuration {
		t.Fatalf("lease=%v", remaining)
	}
	_, got, err = limiter.TryAcquire(ctx)
	if err != nil || !got {
		t.Fatal(err)
	}
	if score := client.ZScore(ctx, "permits", member.Member.(string)).Val(); score != member.Score {
		t.Fatal("existing permit was renewed")
	}
	// Simulate a crashed worker whose fixed lease has expired.
	if err := client.ZAdd(ctx, "permits", redis.Z{Member: member.Member, Score: float64(now.Add(-time.Second).UnixMilli())}).Err(); err != nil {
		t.Fatal(err)
	}
	_, got, err = limiter.TryAcquire(ctx)
	if err != nil || !got {
		t.Fatalf("expired permit not reclaimed: %v", err)
	}
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	if client.ZCard(ctx, "permits").Val() != 2 {
		t.Fatal("expired owner removed another permit")
	}
	if ttl := client.PTTL(ctx, "permits").Val(); ttl <= 0 || ttl > LeaseDuration {
		t.Fatalf("key TTL=%v", ttl)
	}
}

func TestRedisPermitsFailClosed(t *testing.T) {
	client := isolatedRedis(t)
	limiter, _ := New(client, "permits", 5)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, got, err := limiter.TryAcquire(ctx); got || err == nil {
		t.Fatal("cancelled caller acquired")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if _, got, err := limiter.TryAcquire(context.Background()); got || err == nil {
		t.Fatal("Redis failure must not allow AI")
	}
}
