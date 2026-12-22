package scanlock

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisLockIsOwnerSafeAndRenewable(t *testing.T) {
	client := isolatedRedis(t)
	other := redis.NewClient(client.Options())
	t.Cleanup(func() { _ = other.Close() })
	locker, err := NewRedis(client, "task-engine:test:daily-scan")
	if err != nil {
		t.Fatal(err)
	}
	otherLocker, err := NewRedis(other, "task-engine:test:daily-scan")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	lease, acquired, err := locker.TryAcquire(ctx, 200*time.Millisecond)
	if err != nil || !acquired {
		t.Fatalf("acquired=%t err=%v", acquired, err)
	}
	if _, acquired, err := otherLocker.TryAcquire(ctx, 200*time.Millisecond); err != nil || acquired {
		t.Fatalf("second acquired=%t err=%v", acquired, err)
	}
	time.Sleep(80 * time.Millisecond)
	if err := lease.Renew(ctx, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if ttl := client.PTTL(ctx, "task-engine:test:daily-scan").Val(); ttl < 200*time.Millisecond {
		t.Fatalf("renewed TTL=%s", ttl)
	}

	// Simulate expiry followed by another owner. The old owner must neither
	// renew nor delete the replacement lock.
	if err := client.Set(ctx, "task-engine:test:daily-scan", "replacement-owner", time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if err := lease.Renew(ctx, time.Second); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("renew error=%v", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if value := client.Get(ctx, "task-engine:test:daily-scan").Val(); value != "replacement-owner" {
		t.Fatalf("replacement lock value=%q", value)
	}
}

func isolatedRedis(t *testing.T) *redis.Client {
	t.Helper()
	bin, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server not installed; Redis integration test unavailable")
	}
	dir, err := os.MkdirTemp("", "scan-lock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "redis.sock")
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
