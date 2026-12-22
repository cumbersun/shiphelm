package inspectionauth

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type inspectionLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *inspectionLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}
func (b *inspectionLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCredentialRedisDoesNotLogPlaintextCommandArguments(t *testing.T) {
	addr := os.Getenv("INSPECTION_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("dedicated test Redis required")
	}
	var logs inspectionLogBuffer
	logx.SetWriter(logx.NewWriter(&logs))
	redis.SetSlowThreshold(0)
	t.Cleanup(func() { redis.SetSlowThreshold(100 * time.Millisecond); logx.SetWriter(logx.NewWriter(os.Stderr)) })
	cache := NewRedisCache(redis.RedisConf{Host: addr, Type: "node"}, "inspection_log_test_"+uuid.NewString())
	defer cache.Close()
	token, hash, _ := GenerateToken()
	ctx := context.Background()
	if err := cache.WithLock(ctx, func(ctx context.Context) error {
		return cache.Write(ctx, []Credential{{ID: "log-test", Token: token, TokenHash: hash}})
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), token) {
		t.Fatal("Redis slow logger leaked plaintext command arguments")
	}
}
