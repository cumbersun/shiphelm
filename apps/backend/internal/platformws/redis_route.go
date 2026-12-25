/**
 * @file apps/backend/internal/platformws/redis_route.go
 * @module backend/platform-ws
 * @description Redis 仅保存 Gateway→Backend 实例临时路由并发布新 Run 信号；业务事实仍在 PostgreSQL。
 * @owner Snow-Web3-BE
 */
package platformws

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	dispatchChannel   = "codrive:local-gateway:dispatch"
	disconnectChannel = "codrive:local-gateway:disconnect"
)

type RouteBridge interface {
	Publish(context.Context, string) error
	Online(context.Context, string) error
	Offline(context.Context, string) error
}

type DisconnectBridge interface {
	PublishDisconnect(context.Context, string) error
}

type RedisRouteBridge struct {
	client     redis.UniversalClient
	instanceID string
	prefix     string
}

func NewRedisRouteBridge(client redis.UniversalClient, keyPrefix, instanceID string) *RedisRouteBridge {
	if client == nil {
		return nil
	}
	return &RedisRouteBridge{client: client, instanceID: instanceID, prefix: keyPrefix + ":local-gateway:route:"}
}

func (r *RedisRouteBridge) Publish(ctx context.Context, gatewayID string) error {
	return r.client.Publish(ctx, dispatchChannel, gatewayID).Err()
}

func (r *RedisRouteBridge) PublishDisconnect(ctx context.Context, gatewayID string) error {
	return r.client.Publish(ctx, disconnectChannel, gatewayID).Err()
}

func (r *RedisRouteBridge) Online(ctx context.Context, gatewayID string) error {
	return r.client.Set(ctx, r.prefix+gatewayID, r.instanceID, 60*time.Second).Err()
}

func (r *RedisRouteBridge) Offline(ctx context.Context, gatewayID string) error {
	return r.client.Eval(ctx, `if redis.call('GET',KEYS[1]) == ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`, []string{r.prefix + gatewayID}, r.instanceID).Err()
}

func (r *RedisRouteBridge) Start(ctx context.Context, hub *Hub) {
	if r == nil || hub == nil {
		return
	}
	go func() {
		backoff := time.Second
		for ctx.Err() == nil {
			sub := r.client.Subscribe(ctx, dispatchChannel, disconnectChannel)
			channel := sub.Channel()
			for message := range channel {
				switch message.Channel {
				case disconnectChannel:
					hub.disconnectLocal(message.Payload)
				default:
					_ = hub.notifyLocal(ctx, message.Payload)
				}
			}
			_ = sub.Close()
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
	}()
}
