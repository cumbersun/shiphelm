// Package scanlock provides the renewable Redis lock used to ensure that only
// one Data Platform replica scans the global TaskEngine work-item set.
package scanlock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrLeaseLost = errors.New("daily scan Redis lock lease was lost")

const renewScript = `
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
return 0
`

const releaseScript = `
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
`

type Lease interface {
	Renew(context.Context, time.Duration) error
	Release(context.Context) error
}

type Provider interface {
	TryAcquire(context.Context, time.Duration) (Lease, bool, error)
}

type Redis struct {
	client redis.UniversalClient
	key    string
}

type redisLease struct {
	client redis.UniversalClient
	key    string
	token  string
}

func NewRedis(client redis.UniversalClient, key string) (*Redis, error) {
	key = strings.TrimSpace(key)
	if client == nil || key == "" {
		return nil, errors.New("daily scan Redis client and lock key are required")
	}
	return &Redis{client: client, key: key}, nil
}

func (lock *Redis) TryAcquire(ctx context.Context, leaseDuration time.Duration) (Lease, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if leaseDuration <= 0 {
		return nil, false, errors.New("daily scan Redis lock lease duration must be positive")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, false, fmt.Errorf("create daily scan Redis lock token: %w", err)
	}
	token := hex.EncodeToString(nonce[:])
	acquired, err := lock.client.SetNX(ctx, lock.key, token, leaseDuration).Result()
	if err != nil {
		return nil, false, fmt.Errorf("acquire daily scan Redis lock: %w", err)
	}
	if !acquired {
		return nil, false, nil
	}
	return &redisLease{client: lock.client, key: lock.key, token: token}, true, nil
}

func (lease *redisLease) Renew(ctx context.Context, leaseDuration time.Duration) error {
	if leaseDuration <= 0 {
		return errors.New("daily scan Redis lock lease duration must be positive")
	}
	renewed, err := lease.client.Eval(ctx, renewScript, []string{lease.key}, lease.token, leaseDuration.Milliseconds()).Int()
	if err != nil {
		return fmt.Errorf("renew daily scan Redis lock: %w", err)
	}
	if renewed != 1 {
		return ErrLeaseLost
	}
	return nil
}

func (lease *redisLease) Release(ctx context.Context) error {
	if _, err := lease.client.Eval(ctx, releaseScript, []string{lease.key}, lease.token).Int(); err != nil {
		return fmt.Errorf("release daily scan Redis lock: %w", err)
	}
	return nil
}
