// Package aipermits implements non-renewing cluster-wide TaskEngine AI permits.
package aipermits

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Jobs stop at 100s. The extra 10s is a cancellation grace period, not extra
// processing time. No member's lease is ever renewed.
const LeaseDuration = 110 * time.Second

// Redis TIME avoids differences between node clocks. Only successful acquisition
// changes key TTL; that TTL cleans up the whole set, not individual member leases.
const acquireScript = `
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now)
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[1]) then return 0 end
redis.call('ZADD', KEYS[1], now + tonumber(ARGV[2]), ARGV[3])
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`

type Limiter struct {
	client redis.UniversalClient
	key    string
	limit  int
}

func New(client redis.UniversalClient, key string, limit int) (*Limiter, error) {
	if client == nil || strings.TrimSpace(key) == "" || limit <= 0 {
		return nil, fmt.Errorf("AI permits require Redis client, key and positive limit")
	}
	return &Limiter{client: client, key: key, limit: limit}, nil
}

func (l *Limiter) TryAcquire(ctx context.Context) (func(context.Context) error, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, false, err
	}
	token := hex.EncodeToString(nonce[:])
	acquireCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	got, err := l.client.Eval(acquireCtx, acquireScript, []string{l.key}, l.limit, LeaseDuration.Milliseconds(), token).Int()
	if err != nil {
		return nil, false, fmt.Errorf("acquire TaskEngine AI permit: %w", err)
	}
	if got != 1 {
		return nil, false, nil
	}
	return func(ctx context.Context) error {
		// A random token identifies this lease. A delayed/double release cannot
		// remove another worker's permit, even after expiry and reacquisition.
		return l.client.ZRem(ctx, l.key, token).Err()
	}, true, nil
}
