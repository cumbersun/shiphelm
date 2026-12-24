package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

const (
	DefaultLocalLoginMaxAttempts = 10
	DefaultLocalLoginWindow      = 5 * time.Minute
)

// LoginRateLimiter tracks failed local login attempts per bucket to mitigate brute-force
// and credential stuffing attacks.
type LoginRateLimiter interface {
	Check(ctx context.Context, key string, maxAttempts int) (allowed bool, retryAfter time.Duration, err error)
	RecordFailure(ctx context.Context, key string, window time.Duration) error
	Reset(ctx context.Context, key string) error
}

// LocalLoginRateLimitKey derives an opaque hashed key from client IP and normalized username
// so raw usernames do not leak into Redis key listings.
func LocalLoginRateLimitKey(clientIP, username string) string {
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		ip = "unknown"
	}
	u := NormalizeLocalUsername(username)
	sum := sha256.Sum256([]byte(ip + "\x00" + u))
	return hex.EncodeToString(sum[:16])
}

type redisLoginRateLimiter struct {
	rds            *redis.Redis
	redisKeyPrefix string
}

// NewRedisLoginRateLimiter builds a Redis-backed fixed-window rate limiter.
func NewRedisLoginRateLimiter(rds *redis.Redis, redisKeyPrefix string) LoginRateLimiter {
	if rds == nil || strings.TrimSpace(redisKeyPrefix) == "" {
		return nil
	}
	return &redisLoginRateLimiter{
		rds:            rds,
		redisKeyPrefix: strings.TrimSpace(redisKeyPrefix),
	}
}

func (l *redisLoginRateLimiter) redisKey(key string) string {
	return fmt.Sprintf("%s:system:auth:local_rl:%s", l.redisKeyPrefix, strings.TrimSpace(key))
}

func (l *redisLoginRateLimiter) Check(ctx context.Context, key string, maxAttempts int) (bool, time.Duration, error) {
	if l == nil || l.rds == nil || maxAttempts <= 0 {
		return true, 0, nil
	}
	rk := l.redisKey(key)
	raw, err := l.rds.GetCtx(ctx, rk)
	if err == redis.Nil || strings.TrimSpace(raw) == "" {
		return true, 0, nil
	}
	if err != nil {
		return true, 0, err
	}
	count, parseErr := strconv.Atoi(strings.TrimSpace(raw))
	if parseErr != nil || count < maxAttempts {
		return true, 0, nil
	}
	ttlSecs, ttlErr := l.rds.TtlCtx(ctx, rk)
	if ttlErr != nil || ttlSecs <= 0 {
		return false, time.Second, nil
	}
	return false, time.Duration(ttlSecs) * time.Second, nil
}

func (l *redisLoginRateLimiter) RecordFailure(ctx context.Context, key string, window time.Duration) error {
	if l == nil || l.rds == nil {
		return nil
	}
	if window <= 0 {
		window = DefaultLocalLoginWindow
	}
	rk := l.redisKey(key)
	count, err := l.rds.IncrCtx(ctx, rk)
	if err != nil {
		return err
	}
	ttlSecs := int(window.Seconds())
	if ttlSecs < 1 {
		ttlSecs = 1
	}
	if count == 1 {
		if err := l.rds.ExpireCtx(ctx, rk, ttlSecs); err != nil {
			return err
		}
	}
	return nil
}

func (l *redisLoginRateLimiter) Reset(ctx context.Context, key string) error {
	if l == nil || l.rds == nil {
		return nil
	}
	_, err := l.rds.DelCtx(ctx, l.redisKey(key))
	return err
}

// MemoryLoginRateLimiter provides an in-process rate limiter suitable for unit tests.
type MemoryLoginRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]memoryRateBucket
}

type memoryRateBucket struct {
	count     int
	expiresAt time.Time
}

func NewMemoryLoginRateLimiter() *MemoryLoginRateLimiter {
	return &MemoryLoginRateLimiter{
		buckets: make(map[string]memoryRateBucket),
	}
}

func (m *MemoryLoginRateLimiter) Check(_ context.Context, key string, maxAttempts int) (bool, time.Duration, error) {
	if m == nil || maxAttempts <= 0 {
		return true, 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	b, ok := m.buckets[key]
	if !ok || now.After(b.expiresAt) {
		delete(m.buckets, key)
		return true, 0, nil
	}
	if b.count >= maxAttempts {
		retry := time.Until(b.expiresAt)
		if retry < time.Second {
			retry = time.Second
		}
		return false, retry, nil
	}
	return true, 0, nil
}

func (m *MemoryLoginRateLimiter) RecordFailure(_ context.Context, key string, window time.Duration) error {
	if m == nil {
		return nil
	}
	if window <= 0 {
		window = DefaultLocalLoginWindow
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	b, ok := m.buckets[key]
	if !ok || now.After(b.expiresAt) {
		m.buckets[key] = memoryRateBucket{count: 1, expiresAt: now.Add(window)}
		return nil
	}
	b.count++
	m.buckets[key] = b
	return nil
}

func (m *MemoryLoginRateLimiter) Reset(_ context.Context, key string) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.buckets, key)
	return nil
}
