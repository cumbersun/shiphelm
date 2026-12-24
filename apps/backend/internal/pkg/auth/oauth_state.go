package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

const defaultOAuthStateTTL = 10 * time.Minute

// ErrInvalidOAuthState is returned when an OAuth CSRF state token is missing, malformed, expired, or replayed.
var ErrInvalidOAuthState = errors.New("invalid or expired oauth state")

// OAuthState holds server-side metadata bound to a one-time OAuth CSRF state token.
type OAuthState struct {
	Provider  string `json:"provider"`
	ReturnTo  string `json:"return_to,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// OAuthStateStore issues and atomically consumes one-time OAuth CSRF state tokens.
type OAuthStateStore interface {
	Issue(ctx context.Context, provider, returnTo string, ttl time.Duration) (string, error)
	Consume(ctx context.Context, provider, state string) (*OAuthState, error)
}

type redisOAuthStateStore struct {
	rds            *redis.Redis
	redisKeyPrefix string
}

var _ OAuthStateStore = (*redisOAuthStateStore)(nil)

// NewRedisOAuthStateStore creates a Redis-backed one-time OAuth CSRF state store.
func NewRedisOAuthStateStore(rds *redis.Redis, redisKeyPrefix string) OAuthStateStore {
	if rds == nil || strings.TrimSpace(redisKeyPrefix) == "" {
		return nil
	}
	return &redisOAuthStateStore{
		rds:            rds,
		redisKeyPrefix: strings.TrimSpace(redisKeyPrefix),
	}
}

func (s *redisOAuthStateStore) stateKey(provider, state string) string {
	return fmt.Sprintf("%s:system:auth:oauth:%s:state:%s", s.redisKeyPrefix, provider, state)
}

func (s *redisOAuthStateStore) Issue(ctx context.Context, provider, returnTo string, ttl time.Duration) (string, error) {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		return "", errors.New("oauth provider is required")
	}
	if ttl <= 0 {
		ttl = defaultOAuthStateTTL
	}
	ttlSeconds := int(ttl.Seconds())
	if ttlSeconds < 1 {
		ttlSeconds = 1
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate oauth state: %w", err)
	}
	state := base64.RawURLEncoding.EncodeToString(raw)

	payload := OAuthState{
		Provider:  p,
		ReturnTo:  strings.TrimSpace(returnTo),
		CreatedAt: time.Now().UTC().Unix(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal oauth state: %w", err)
	}
	if err := s.rds.SetexCtx(ctx, s.stateKey(p, state), string(encoded), ttlSeconds); err != nil {
		return "", fmt.Errorf("store oauth state: %w", err)
	}
	return state, nil
}

// Atomic GET + DEL so concurrent or repeated callback replays cannot consume the same state twice.
const consumeOAuthStateLua = `
local val = redis.call('GET', KEYS[1])
if not val then
	return ''
end
redis.call('DEL', KEYS[1])
return val
`

func (s *redisOAuthStateStore) Consume(ctx context.Context, provider, state string) (*OAuthState, error) {
	p := strings.ToLower(strings.TrimSpace(provider))
	st := strings.TrimSpace(state)
	if p == "" || st == "" || len(st) > 256 {
		return nil, ErrInvalidOAuthState
	}

	raw, err := s.rds.EvalCtx(ctx, consumeOAuthStateLua, []string{s.stateKey(p, st)})
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, ErrInvalidOAuthState
		}
		return nil, fmt.Errorf("consume oauth state: %w", err)
	}
	str, _ := raw.(string)
	if strings.TrimSpace(str) == "" {
		return nil, ErrInvalidOAuthState
	}
	var payload OAuthState
	if err := json.Unmarshal([]byte(str), &payload); err != nil {
		return nil, ErrInvalidOAuthState
	}
	if strings.ToLower(strings.TrimSpace(payload.Provider)) != p {
		return nil, ErrInvalidOAuthState
	}
	return &payload, nil
}
