package redisconnection

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/aipermits"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
)

// Three isolated local masters exercise real slot discovery, authentication and
// Lua semantics. No existing Redis instance or business data is accessed.
func TestRedisClusterPermitsAndScanLock(t *testing.T) {
	seed := startRedisCluster(t)
	cfg := config.RedisConfig{Type: "cluster", Addr: seed.Options().Addr, Username: seed.Options().Username, Password: seed.Options().Password}
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	other, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}

	// Confirm these keys cannot be served by the configured seed itself.
	remoteKey := func(prefix string) string {
		t.Helper()
		for i := 0; i < 100; i++ {
			key := fmt.Sprintf("%s:%d", prefix, i)
			err := seed.Get(ctx, key).Err()
			if err != nil && strings.HasPrefix(err.Error(), "MOVED ") {
				return key
			}
			if err != nil && !errors.Is(err, redis.Nil) {
				t.Fatal(err)
			}
		}
		t.Fatal("could not find a key outside seed slots")
		return ""
	}
	prefix := fmt.Sprintf("data-platform:redis-test:%d", time.Now().UnixNano())
	permitKey := remoteKey(prefix + ":ai-permits")
	lockKey := remoteKey(prefix + ":scan-lock")
	limiter, err := aipermits.New(client, permitKey, 3)
	if err != nil {
		t.Fatal(err)
	}
	secondLimiter, err := aipermits.New(other, permitKey, 3)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		release  func(context.Context) error
		acquired bool
		err      error
	}
	results := make(chan result, 12)
	for i := 0; i < 12; i++ {
		current := limiter
		if i%2 == 0 {
			current = secondLimiter
		}
		go func() { release, acquired, err := current.TryAcquire(ctx); results <- result{release, acquired, err} }()
	}
	var releases []func(context.Context) error
	for i := 0; i < 12; i++ {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.acquired {
			releases = append(releases, r.release)
		}
	}
	if len(releases) != 3 {
		t.Fatalf("acquired=%d, want global limit 3", len(releases))
	}
	if err := releases[0](ctx); err != nil {
		t.Fatal(err)
	}
	replacement, acquired, err := secondLimiter.TryAcquire(ctx)
	if err != nil || !acquired {
		t.Fatalf("replacement acquired=%t: %v", acquired, err)
	}
	if err := releases[0](ctx); err != nil {
		t.Fatal(err)
	}
	if got := client.ZCard(ctx, permitKey).Val(); got != 3 {
		t.Fatalf("old release removed a new permit: %d", got)
	}
	for _, release := range releases {
		if err := release(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := replacement(ctx); err != nil {
		t.Fatal(err)
	}

	locker, err := scanlock.NewRedis(client, lockKey)
	if err != nil {
		t.Fatal(err)
	}
	secondLocker, err := scanlock.NewRedis(other, lockKey)
	if err != nil {
		t.Fatal(err)
	}
	lease, acquired, err := locker.TryAcquire(ctx, time.Second)
	if err != nil || !acquired {
		t.Fatalf("lock acquired=%t: %v", acquired, err)
	}
	if _, acquired, err := secondLocker.TryAcquire(ctx, time.Second); err != nil || acquired {
		t.Fatalf("second lock acquired=%t: %v", acquired, err)
	}
	if err := lease.Renew(ctx, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if ttl := client.PTTL(ctx, lockKey).Val(); ttl < 4*time.Second {
		t.Fatalf("renewed TTL=%s", ttl)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatal(err)
	}
	nextLease, acquired, err := secondLocker.TryAcquire(ctx, 5*time.Second)
	if err != nil || !acquired {
		t.Fatalf("next lock acquired=%t: %v", acquired, err)
	}
	if err := lease.Renew(ctx, time.Second); !errors.Is(err, scanlock.ErrLeaseLost) {
		t.Fatalf("old owner renewal: %v", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if err := nextLease.Renew(ctx, 5*time.Second); err != nil {
		t.Fatalf("old release removed new lock: %v", err)
	}
	if err := nextLease.Release(ctx); err != nil {
		t.Fatal(err)
	}

	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if _, acquired, err := limiter.TryAcquire(ctx); err == nil || acquired {
		t.Fatal("failed Redis granted a permit")
	}
	if _, acquired, err := locker.TryAcquire(ctx, time.Second); err == nil || acquired {
		t.Fatal("failed Redis granted a lock")
	}
}

func startRedisCluster(t *testing.T) *redis.Client {
	t.Helper()
	// Opt in only for a dedicated local test cluster. Use unique, expiring keys;
	// never flush the database or modify cluster topology in this mode.
	if addr := strings.TrimSpace(os.Getenv("DATA_PLATFORM_TEST_REDIS_CLUSTER_ADDR")); addr != "" {
		client := redis.NewClient(&redis.Options{
			Addr: addr, Username: os.Getenv("DATA_PLATFORM_TEST_REDIS_CLUSTER_USERNAME"),
			Password:   os.Getenv("DATA_PLATFORM_TEST_REDIS_CLUSTER_PASSWORD"),
			MaxRetries: -1, ContextTimeoutEnabled: true,
		})
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	server, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server unavailable; cluster integration test requires Redis 7+")
	}
	cli, err := exec.LookPath("redis-cli")
	if err != nil {
		t.Skip("redis-cli unavailable; cluster integration test unavailable")
	}
	const password = "isolated-cluster-test"
	var addrs []string
	var clients []*redis.Client
	for i := 0; i < 3; i++ {
		// Reserve both ports while choosing them, then release for redis-server.
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		bus, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			_ = listener.Close()
			t.Fatal(err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		busPort := bus.Addr().(*net.TCPAddr).Port
		addr := listener.Addr().String()
		_ = listener.Close()
		_ = bus.Close()
		dir := t.TempDir()
		logPath := filepath.Join(dir, "redis.log")
		cmd := exec.Command(server, "--bind", "127.0.0.1", "--port", strconv.Itoa(port),
			"--cluster-port", strconv.Itoa(busPort), "--cluster-enabled", "yes",
			"--cluster-config-file", filepath.Join(dir, "nodes.conf"), "--cluster-node-timeout", "1000",
			"--cluster-announce-ip", "127.0.0.1", "--requirepass", password, "--masterauth", password,
			"--save", "", "--appendonly", "no", "--dir", dir, "--logfile", logPath)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		node := redis.NewClient(&redis.Options{Addr: addr, Password: password, MaxRetries: -1, ContextTimeoutEnabled: true})
		t.Cleanup(func() { _ = node.Close() })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		for node.Ping(ctx).Err() != nil {
			if ctx.Err() != nil {
				cancel()
				log, _ := os.ReadFile(logPath)
				t.Fatalf("Redis did not start: %s", log)
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		addrs = append(addrs, addr)
		clients = append(clients, node)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	args := append([]string{"--cluster", "create"}, addrs...)
	args = append(args, "--cluster-replicas", "0", "--cluster-yes")
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Env = append(os.Environ(), "REDISCLI_AUTH="+password)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create cluster: %v\n%s", err, output)
	}
	for _, node := range clients {
		for {
			info, err := node.ClusterInfo(ctx).Result()
			if err == nil && strings.Contains(info, "cluster_state:ok") {
				break
			}
			if ctx.Err() != nil {
				t.Fatalf("cluster not ready: %v, %s", err, info)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	return clients[0]
}
