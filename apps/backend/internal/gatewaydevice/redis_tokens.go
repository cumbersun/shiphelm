/**
 * @file apps/backend/internal/gatewaydevice/redis_tokens.go
 * @module backend/gateway-device
 * @description Redis 一次性安装 Token 状态；GETDEL 原子消费，Redis 不可用时绑定关闭。
 * @owner Snow-Web3-BE
 */
package gatewaydevice

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

type RedisTokenStore struct {
	redis  *redis.Redis
	prefix string
}

func NewRedisTokenStore(client *redis.Redis, prefix string) *RedisTokenStore {
	if client == nil {
		return nil
	}
	return &RedisTokenStore{redis: client, prefix: prefix + ":local-gateway:install:"}
}

func (s *RedisTokenStore) Put(ctx context.Context, jti, userID string, ttlSeconds int) error {
	if s == nil || s.redis == nil {
		return ErrBindingDisabled
	}
	return s.redis.SetexCtx(ctx, s.prefix+jti, userID, ttlSeconds)
}

func (s *RedisTokenStore) Consume(ctx context.Context, jti string) (string, error) {
	if s == nil || s.redis == nil {
		return "", ErrBindingDisabled
	}
	value, err := s.redis.GetDelCtx(ctx, s.prefix+jti)
	if err != nil || value == "" {
		if errors.Is(err, redis.Nil) || value == "" {
			return "", ErrInstallTokenUsed
		}
		return "", err
	}
	return value, nil
}
