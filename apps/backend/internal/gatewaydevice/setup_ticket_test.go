package gatewaydevice

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type setupDevices struct {
	memoryDevices
	device Device
	status Status
}

func (d *setupDevices) Status(context.Context, string) (Status, error) { return d.status, nil }
func (d *setupDevices) Authenticate(_ context.Context, token string) (Device, error) {
	if token != "device-proof" {
		return Device{}, ErrBindingDisabled
	}
	return d.device, nil
}

func setupTicketFixture(t *testing.T) (*SetupTicketService, *setupDevices, *miniredis.Miniredis) {
	t.Helper()
	r := miniredis.RunT(t)
	devices := &setupDevices{device: Device{ID: "gateway-1", UserID: "user-1"}, status: Status{GatewayID: "gateway-1", Online: true, SupportsProviderSetupV1: true}}
	service := NewSetupTicketService(NewRedisSetupTicketStore(redis.MustNewRedis(redis.RedisConf{Host: r.Addr(), Type: "node"}), "test"), devices)
	return service, devices, r
}

func TestSetupTicketChecksAllBindingsBeforeAtomicConsume(t *testing.T) {
	s, _, r := setupTicketFixture(t)
	ctx := context.Background()
	ticket, err := s.Issue(ctx, "user-1", "gateway-1", "codex", "https://app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(ticket.Ticket) != 43 || time.Until(ticket.ExpiresAt) > time.Minute {
		t.Fatal("ticket entropy or TTL")
	}
	for _, key := range r.Keys() {
		if key == ticket.Ticket {
			t.Fatal("plain ticket used as Redis key")
		}
	}
	for _, bad := range []struct{ token, provider, origin string }{
		{"bad-device", "codex", "https://app.example.com"},
		{"device-proof", "cursor", "https://app.example.com"},
		{"device-proof", "codex", "https://evil.example.com"},
	} {
		if _, err := s.Consume(ctx, ticket.Ticket, bad.token, bad.provider, bad.origin); err == nil {
			t.Fatal("accepted wrong binding")
		}
	}
	grant, err := s.Consume(ctx, ticket.Ticket, "device-proof", "codex", "https://app.example.com")
	if err != nil || grant.UserID != "user-1" || grant.GatewayID != "gateway-1" {
		t.Fatalf("grant=%+v err=%v", grant, err)
	}
	if _, err := s.Consume(ctx, ticket.Ticket, "device-proof", "codex", "https://app.example.com"); !errors.Is(err, ErrSetupTicketInvalid) {
		t.Fatalf("replay err=%v", err)
	}
}

func TestSetupTicketConcurrentConsumersAndExpiry(t *testing.T) {
	s, devices, r := setupTicketFixture(t)
	ctx := context.Background()
	ticket, err := s.Issue(ctx, "user-1", "gateway-1", "claude", "https://app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.Consume(ctx, ticket.Ticket, "device-proof", "claude", "https://app.example.com"); e == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("successful consumers=%d", successes.Load())
	}
	ticket, _ = s.Issue(ctx, "user-1", "gateway-1", "claude", "https://app.example.com")
	r.FastForward(61 * time.Second)
	if _, err := s.Consume(ctx, ticket.Ticket, "device-proof", "claude", "https://app.example.com"); !errors.Is(err, ErrSetupTicketInvalid) {
		t.Fatalf("expired err=%v", err)
	}
	ticket, _ = s.Issue(ctx, "user-1", "gateway-1", "claude", "https://app.example.com")
	devices.status.GatewayID = "replacement"
	if _, err := s.Consume(ctx, ticket.Ticket, "device-proof", "claude", "https://app.example.com"); err == nil {
		t.Fatal("accepted revoked binding")
	}
}

func TestSetupTicketRejectsUnavailableBindingAndProvider(t *testing.T) {
	s, d, _ := setupTicketFixture(t)
	for _, provider := range []string{"", "shell", "CODEX"} {
		if _, err := s.Issue(context.Background(), "user-1", "gateway-1", provider, "https://app.example.com"); err == nil {
			t.Fatal("unsupported provider")
		}
	}
	if _, err := s.Issue(context.Background(), "user-1", "other", "codex", "https://app.example.com"); err == nil {
		t.Fatal("wrong device")
	}
	d.status.SupportsProviderSetupV1 = false
	if _, err := s.Issue(context.Background(), "user-1", "gateway-1", "codex", "https://app.example.com"); err == nil {
		t.Fatal("legacy gateway")
	}
}
