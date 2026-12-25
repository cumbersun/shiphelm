package gatewaydevice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

var ErrSetupTicketInvalid = errors.New("setup ticket is invalid, expired, or belongs to another binding")

// SetupGrant contains authorization only. It must never contain CLI credentials.
type SetupGrant struct {
	UserID          string `json:"user_id"`
	GatewayID       string `json:"gateway_id"`
	Provider        string `json:"provider"`
	Origin          string `json:"origin"`
	BindingRevision string `json:"binding_revision"`
}

type SetupTicket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

type SetupTicketStore interface {
	Put(context.Context, string, SetupGrant, int) error
	Consume(context.Context, string, SetupGrant) (SetupGrant, error)
}

type SetupTicketService struct {
	store   SetupTicketStore
	devices DeviceRepository
}

func NewSetupTicketService(store SetupTicketStore, devices DeviceRepository) *SetupTicketService {
	return &SetupTicketService{store: store, devices: devices}
}

func validSetupProvider(provider string) bool {
	return provider == "codex" || provider == "cursor" || provider == "claude"
}

func (s *SetupTicketService) Issue(ctx context.Context, userID, gatewayID, provider, origin string) (SetupTicket, error) {
	if s == nil || s.store == nil || s.devices == nil {
		return SetupTicket{}, ErrBindingDisabled
	}
	if userID == "" || gatewayID == "" || !validSetupProvider(provider) {
		return SetupTicket{}, ErrSetupTicketInvalid
	}
	if _, err := protocol.NormalizeConversationOrigins([]string{origin}); err != nil {
		return SetupTicket{}, ErrSetupTicketInvalid
	}
	status, err := s.devices.Status(ctx, userID)
	if err != nil {
		return SetupTicket{}, err
	}
	if status.GatewayID != gatewayID || !status.Online || !status.SupportsProviderSetupV1 {
		return SetupTicket{}, ErrBindingDisabled
	}
	plain := make([]byte, 32)
	if _, err = rand.Read(plain); err != nil {
		return SetupTicket{}, err
	}
	ticket := SetupTicket{Ticket: base64.RawURLEncoding.EncodeToString(plain), ExpiresAt: time.Now().UTC().Add(time.Minute)}
	grant := SetupGrant{UserID: userID, GatewayID: gatewayID, Provider: provider, Origin: origin, BindingRevision: status.BindingRevision}
	if err = s.store.Put(ctx, setupTicketDigest(ticket.Ticket), grant, 60); err != nil {
		return SetupTicket{}, err
	}
	return ticket, nil
}

func (s *SetupTicketService) Consume(ctx context.Context, ticket, deviceToken, provider, origin string) (SetupGrant, error) {
	if s == nil || s.store == nil || s.devices == nil {
		return SetupGrant{}, ErrBindingDisabled
	}
	if len(ticket) != 43 || !validSetupProvider(provider) {
		return SetupGrant{}, ErrSetupTicketInvalid
	}
	device, err := s.devices.Authenticate(ctx, deviceToken)
	if err != nil || device.Revoked || device.ID == "" || device.UserID == "" || (device.Platform != "" && !IsSupportedPlatform(device.Platform)) {
		return SetupGrant{}, ErrSetupTicketInvalid
	}
	status, err := s.devices.Status(ctx, device.UserID)
	if err != nil {
		return SetupGrant{}, err
	}
	if status.GatewayID != device.ID || !status.Online || !status.SupportsProviderSetupV1 {
		return SetupGrant{}, ErrSetupTicketInvalid
	}
	return s.store.Consume(ctx, setupTicketDigest(ticket), SetupGrant{UserID: device.UserID, GatewayID: device.ID, Provider: provider, Origin: origin, BindingRevision: status.BindingRevision})
}

func setupTicketDigest(ticket string) string {
	sum := sha256.Sum256([]byte(ticket))
	return hex.EncodeToString(sum[:])
}

type RedisSetupTicketStore struct {
	redis  *redis.Redis
	prefix string
}

func NewRedisSetupTicketStore(client *redis.Redis, prefix string) *RedisSetupTicketStore {
	return &RedisSetupTicketStore{redis: client, prefix: prefix + ":local-gateway:provider-setup:v1:"}
}

func (s *RedisSetupTicketStore) Put(ctx context.Context, key string, grant SetupGrant, ttl int) error {
	if s == nil || s.redis == nil {
		return ErrBindingDisabled
	}
	data, err := json.Marshal(grant)
	if err != nil {
		return err
	}
	return s.redis.SetexCtx(ctx, s.prefix+key, string(data), ttl)
}

// Validate every binding before deleting; a wrong caller cannot burn a ticket.
const consumeSetupTicketScript = `
local raw=redis.call('GET',KEYS[1])
if not raw then return '' end
local grant=cjson.decode(raw)
if grant.user_id~=ARGV[1] or grant.gateway_id~=ARGV[2] or grant.provider~=ARGV[3] or grant.origin~=ARGV[4] or grant.binding_revision~=ARGV[5] then return '' end
redis.call('DEL',KEYS[1])
return raw`

func (s *RedisSetupTicketStore) Consume(ctx context.Context, key string, expected SetupGrant) (SetupGrant, error) {
	if s == nil || s.redis == nil {
		return SetupGrant{}, ErrBindingDisabled
	}
	value, err := s.redis.EvalCtx(ctx, consumeSetupTicketScript, []string{s.prefix + key}, expected.UserID, expected.GatewayID, expected.Provider, expected.Origin, expected.BindingRevision)
	if err != nil {
		return SetupGrant{}, err
	}
	raw, ok := value.(string)
	if !ok || raw == "" {
		return SetupGrant{}, ErrSetupTicketInvalid
	}
	var grant SetupGrant
	if err = json.Unmarshal([]byte(raw), &grant); err != nil {
		return SetupGrant{}, ErrSetupTicketInvalid
	}
	return grant, nil
}
