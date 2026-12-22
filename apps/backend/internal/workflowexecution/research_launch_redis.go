package workflowexecution

import (
	"context"
	"encoding/json"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"time"
)

// Credentials expire after five minutes. Retain status for ten minutes from
// creation so the browser can distinguish expired from pending; retries never extend TTL.
const researchLaunchPrefix = "{codrive:cosignal:launch}:"
const researchLaunchRetentionSeconds = 600

type RedisResearchLaunchStore struct{ client *redis.Redis }

func NewRedisResearchLaunchStore(client *redis.Redis) *RedisResearchLaunchStore {
	return &RedisResearchLaunchStore{client: client}
}

type storedResearchLaunch struct {
	Launch     ResearchLaunch `json:"launch"`
	UserID     string         `json:"userId"`
	TicketHash string         `json:"ticketHash"`
	ExpiresMS  int64          `json:"expiresMS"`
}

func launchUnavailable() error {
	return fail(503, "LAUNCH_STORE_UNAVAILABLE", "任务打开凭证服务暂不可用，请稍后重试")
}
func (s *RedisResearchLaunchStore) Create(ctx context.Context, l ResearchLaunch) error {
	if s == nil || s.client == nil {
		return launchUnavailable()
	}
	raw, err := json.Marshal(storedResearchLaunch{l, l.UserID, l.TicketHash, l.ExpiresAt.UnixMilli()})
	if err != nil {
		return err
	}
	result, err := s.client.EvalCtx(ctx, `if redis.call('EXISTS',KEYS[1])==1 or redis.call('EXISTS',KEYS[2])==1 then return 0 end
 redis.call('SET',KEYS[1],ARGV[1],'EX',ARGV[3]);redis.call('SET',KEYS[2],ARGV[2],'EX',ARGV[3]);return 1`, []string{researchLaunchPrefix + "id:" + l.ID, researchLaunchPrefix + "ticket:" + l.TicketHash}, string(raw), l.ID, researchLaunchRetentionSeconds)
	if err != nil || result != int64(1) {
		return launchUnavailable()
	}
	return nil
}
func decodeResearchLaunch(raw string) (ResearchLaunch, error) {
	if raw == "" {
		return ResearchLaunch{}, fail(404, "NOT_FOUND", "打开凭证不存在或已过期")
	}
	var saved storedResearchLaunch
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	saved.Launch.UserID = saved.UserID
	saved.Launch.TicketHash = saved.TicketHash
	return saved.Launch, nil
}
func (s *RedisResearchLaunchStore) ByID(ctx context.Context, id string) (ResearchLaunch, error) {
	if s == nil || s.client == nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	raw, err := s.client.GetCtx(ctx, researchLaunchPrefix+"id:"+id)
	if err != nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	return decodeResearchLaunch(raw)
}
func (s *RedisResearchLaunchStore) ByTicket(ctx context.Context, hash string) (ResearchLaunch, error) {
	if s == nil || s.client == nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	id, err := s.client.GetCtx(ctx, researchLaunchPrefix+"ticket:"+hash)
	if err != nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	if id == "" {
		return ResearchLaunch{}, fail(403, "INVALID_LAUNCH", "打开凭证已失效，请回原节点重试")
	}
	return s.ByID(ctx, id)
}
func (s *RedisResearchLaunchStore) Redeem(ctx context.Context, id, user, hash string) (ResearchLaunch, error) {
	if s == nil || s.client == nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	now := time.Now().UTC()
	result, err := s.client.EvalCtx(ctx, `local raw=redis.call('GET',KEYS[1]);if not raw then return '' end
 local data=cjson.decode(raw)
 if data.userId~=ARGV[1] or data.ticketHash~=ARGV[2] or data.expiresMS<=tonumber(ARGV[3]) then return '' end
 if not data.launch.redeemedAt then
 local ttl=redis.call('PTTL',KEYS[1]);if ttl<=0 then return '' end
 data.launch.redeemedAt=ARGV[4];raw=cjson.encode(data);redis.call('SET',KEYS[1],raw,'PX',ttl)
 end;return raw`, []string{researchLaunchPrefix + "id:" + id}, user, hash, now.UnixMilli(), now.Format(time.RFC3339Nano))
	if err != nil {
		return ResearchLaunch{}, launchUnavailable()
	}
	raw, ok := result.(string)
	if !ok || raw == "" {
		return ResearchLaunch{}, fail(403, "INVALID_LAUNCH", "打开凭证已失效或账号不匹配")
	}
	return decodeResearchLaunch(raw)
}
