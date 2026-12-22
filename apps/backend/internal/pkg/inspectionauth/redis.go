package inspectionauth

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	zeroredis "github.com/zeromicro/go-zero/core/stores/redis"
)

// One snapshot suits the small, manually provisioned credential set. Filtering it
// avoids independent enabled/disabled list caches going stale after updates.
type RedisCache struct {
	client               redis.UniversalClient
	snapshotKey, lockKey string
}
type leaseKey struct{}

// Use a private client without go-zero's argument-dumping slow-log hook. The
// shared client remains unchanged for other modules; credential hashes remain sensitive.
func NewRedisCache(c zeroredis.RedisConf, prefix string) *RedisCache {
	var tlsConfig *tls.Config
	if c.Tls {
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	var client redis.UniversalClient
	if c.Type == "cluster" {
		client = redis.NewClusterClient(&redis.ClusterOptions{Addrs: []string{c.Host}, Username: c.User, Password: c.Pass, TLSConfig: tlsConfig, ContextTimeoutEnabled: true})
	} else {
		client = redis.NewClient(&redis.Options{Addr: c.Host, Username: c.User, Password: c.Pass, TLSConfig: tlsConfig, ContextTimeoutEnabled: true})
	}
	base := prefix + ":{inspection-credentials}:"
	return &RedisCache{client: client, snapshotKey: base + "snapshot", lockKey: base + "lock"}
}
func (r *RedisCache) Close() error { return r.client.Close() }
func (r *RedisCache) Read(ctx context.Context) ([]Credential, bool, error) {
	raw, err := r.client.Get(ctx, r.snapshotKey).Result()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, ErrUnavailable
	}
	if raw == "" {
		return nil, false, nil
	}
	var rows []Credential
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return nil, false, ErrUnavailable
	}
	return rows, true, nil
}
func (r *RedisCache) WithLock(ctx context.Context, fn func(context.Context) error) error {
	// Bound database work well below the lease. Lua checks ownership again on
	// publication so a timed-out/paused reader cannot overwrite a newer snapshot.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	owner := uuid.NewString()
	for {
		ok, err := r.client.SetNX(ctx, r.lockKey, owner, 30*time.Second).Result()
		if err != nil {
			return ErrUnavailable
		}
		if ok {
			break
		}
		select {
		case <-ctx.Done():
			return ErrUnavailable
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = r.client.Eval(releaseCtx, `if redis.call('GET',KEYS[1]) == ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`, []string{r.lockKey}, owner).Result()
	}()
	return fn(context.WithValue(ctx, leaseKey{}, owner))
}
func (r *RedisCache) Invalidate(ctx context.Context) error {
	return r.guarded(ctx, `if redis.call('GET',KEYS[1]) ~= ARGV[1] then return 0 end redis.call('DEL',KEYS[2]) return 1`)
}
func (r *RedisCache) Write(ctx context.Context, rows []Credential) error {
	raw, err := json.Marshal(withoutPlaintext(rows))
	if err != nil {
		return ErrUnavailable
	}
	return r.guarded(ctx, `if redis.call('GET',KEYS[1]) ~= ARGV[1] then return 0 end redis.call('SET',KEYS[2],ARGV[2],'EX',300) return 1`, string(raw))
}
func (r *RedisCache) guarded(ctx context.Context, script string, extra ...any) error {
	owner, _ := ctx.Value(leaseKey{}).(string)
	if owner == "" {
		return ErrUnavailable
	}
	args := append([]any{owner}, extra...)
	result, err := r.client.Eval(ctx, script, []string{r.lockKey, r.snapshotKey}, args...).Result()
	if err != nil || result != int64(1) {
		return ErrUnavailable
	}
	return nil
}
