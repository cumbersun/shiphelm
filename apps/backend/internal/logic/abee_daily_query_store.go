package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"time"
)

type dailyDirectoryRedis interface {
	EvalCtx(context.Context, string, []string, ...any) (any, error)
}
type dailyDirectoryRedisStore struct {
	cache  dailyDirectoryRedis
	prefix string
}

const dailyDirectoryAcceptLua = `
if redis.call('EXISTS',KEYS[3])==1 or redis.call('HEXISTS',KEYS[1],ARGV[1])==1 then return 0 end
if redis.call('HLEN',KEYS[1])>=128 then return -1 end
local same=0
for _,raw in ipairs(redis.call('HVALS',KEYS[1])) do
 local valid,row=pcall(cjson.decode,raw)
 if valid and type(row)=='table' and row.ChatID==ARGV[4] and row.Actor==ARGV[5] then same=same+1 end
end
if same>=8 then return -1 end
redis.call('HSET',KEYS[1],ARGV[1],ARGV[2])
redis.call('ZADD',KEYS[2],ARGV[3],ARGV[1])
redis.call('EXPIRE',KEYS[1],3600);redis.call('EXPIRE',KEYS[2],3600)
return 1`
const dailyDirectoryClaimLua = `
local ids=redis.call('ZRANGEBYSCORE',KEYS[2],'-inf',ARGV[1],'LIMIT',0,4)
local rows={}
for _,id in ipairs(ids) do
 local raw=redis.call('HGET',KEYS[1],id)
 if raw then
  local valid,row=pcall(cjson.decode,raw)
  if valid and type(row)=='table' and row.MessageID==id then
   row.Claim=ARGV[2]..id
   local data=cjson.encode(row)
   redis.call('HSET',KEYS[1],id,data);redis.call('ZADD',KEYS[2],ARGV[3],id)
   table.insert(rows,data)
  else
   redis.call('HSET',KEYS[4],id,raw);redis.call('EXPIRE',KEYS[4],86400)
   redis.call('HDEL',KEYS[1],id);redis.call('ZREM',KEYS[2],id)
  end
 else redis.call('ZREM',KEYS[2],id) end
end
return rows`
const dailyDirectorySaveLua = `
local raw=redis.call('HGET',KEYS[1],ARGV[1])
if not raw then return 0 end
local old=cjson.decode(raw)
if old.Claim~=ARGV[2] then return 0 end
if ARGV[5]=='done' then
 redis.call('HDEL',KEYS[1],ARGV[1]);redis.call('ZREM',KEYS[2],ARGV[1]);redis.call('SET',KEYS[3],ARGV[3],'EX',86400)
else
 redis.call('HSET',KEYS[1],ARGV[1],ARGV[3]);redis.call('ZADD',KEYS[2],ARGV[4],ARGV[1])
end
return 1`

func (s *dailyDirectoryRedisStore) keys(id string) []string {
	return []string{s.prefix + "jobs", s.prefix + "due", s.prefix + "done:" + id, s.prefix + "quarantined"}
}
func (s *dailyDirectoryRedisStore) Accept(ctx context.Context, r dailyDirectoryRequest) (bool, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return false, err
	}
	at := r.AcceptedAt
	if at.IsZero() {
		at = time.Now()
	}
	v, err := s.cache.EvalCtx(ctx, dailyDirectoryAcceptLua, s.keys(r.MessageID), r.MessageID, string(b), at.UnixMilli(), r.ChatID, r.Actor)
	if err != nil {
		return false, err
	}
	n, ok := v.(int64)
	if !ok || n < 0 {
		return false, larkabee.ErrDailyQueryQueueFull
	}
	return n == 1, nil
}
func (s *dailyDirectoryRedisStore) Claim(ctx context.Context, now time.Time) ([]dailyDirectoryRequest, error) {
	v, err := s.cache.EvalCtx(ctx, dailyDirectoryClaimLua, s.keys(""), now.UnixMilli(), newDailyDirectoryClaim(), now.Add(30*time.Second).UnixMilli())
	if err != nil {
		return nil, err
	}
	items, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("invalid daily query claims")
	}
	out := make([]dailyDirectoryRequest, 0, len(items))
	for _, item := range items {
		raw, ok := item.(string)
		var r dailyDirectoryRequest
		if !ok || json.Unmarshal([]byte(raw), &r) != nil {
			return nil, fmt.Errorf("invalid daily query receipt")
		}
		out = append(out, r)
	}
	return out, nil
}
func (s *dailyDirectoryRedisStore) Save(ctx context.Context, r dailyDirectoryRequest, next time.Time, done bool) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	action := "retry"
	if done {
		action = "done"
	}
	v, err := s.cache.EvalCtx(ctx, dailyDirectorySaveLua, s.keys(r.MessageID), r.MessageID, r.Claim, string(b), next.UnixMilli(), action)
	if err != nil {
		return err
	}
	if v != int64(1) {
		return fmt.Errorf("daily query claim changed")
	}
	return nil
}
