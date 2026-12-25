/**
 * @file apps/backend/internal/gatewaydevice/service_test.go
 * @module backend/gateway-device
 * @description TDD 验证一次性安装 Token、单次兑换、旧设备撤销和明文 device token 不落库。
 * @owner Snow-Web3-BE
 */
package gatewaydevice

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

type memoryTokens struct{ values map[string]string }

func (m *memoryTokens) Put(_ context.Context, jti, userID string, _ int) error {
	if m.values == nil {
		m.values = map[string]string{}
	}
	m.values[jti] = userID
	return nil
}
func (m *memoryTokens) Consume(_ context.Context, jti string) (string, error) {
	value, ok := m.values[jti]
	if !ok {
		return "", ErrInstallTokenUsed
	}
	delete(m.values, jti)
	return value, nil
}

type memoryDevices struct {
	lastUser string
	lastHash []byte
	items    map[string]Device
	revoked  map[string]bool
}

func (m *memoryDevices) Bind(_ context.Context, userID string, input BindInput, tokenHash []byte) (Device, error) {
	m.lastUser, m.lastHash = userID, append([]byte(nil), tokenHash...)
	if m.items == nil {
		m.items = map[string]Device{}
	}
	d := Device{ID: "gateway-1", UserID: userID, DeviceName: input.DeviceName, Platform: input.Platform, Arch: input.Arch}
	m.items[d.ID] = d
	return d, nil
}
func (m *memoryDevices) Authenticate(context.Context, string) (Device, error) {
	return Device{}, errors.New("unused")
}
func (m *memoryDevices) Status(context.Context, string) (Status, error) { return Status{}, nil }
func (m *memoryDevices) ListByUser(_ context.Context, userID string) ([]DeviceSummary, error) {
	out := []DeviceSummary{}
	for _, d := range m.items {
		if d.UserID != userID {
			continue
		}
		out = append(out, DeviceSummary{
			GatewayID:  d.ID,
			DeviceName: d.DeviceName,
			Platform:   d.Platform,
			Arch:       d.Arch,
			Revoked:    m.revoked[d.ID],
		})
	}
	return out, nil
}
func (m *memoryDevices) Revoke(_ context.Context, userID, deviceID string) (DeviceSummary, error) {
	d, ok := m.items[deviceID]
	if !ok {
		return DeviceSummary{}, ErrDeviceNotFound
	}
	if d.UserID != userID {
		return DeviceSummary{}, ErrDeviceForbidden
	}
	if m.revoked == nil {
		m.revoked = map[string]bool{}
	}
	m.revoked[deviceID] = true
	return DeviceSummary{
		GatewayID:  d.ID,
		DeviceName: d.DeviceName,
		Platform:   d.Platform,
		Arch:       d.Arch,
		Revoked:    true,
	}, nil
}

func TestInstallTokenIsSingleUseAndDeviceTokenIsHashed(t *testing.T) {
	tokens := &memoryTokens{}
	devices := &memoryDevices{}
	service, err := NewService("secret-at-least-32-bytes-for-tests", tokens, devices)
	if err != nil {
		t.Fatal(err)
	}
	installToken, err := service.IssueInstallToken(context.Background(), "user-1")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jwt.Parse(installToken, func(*jwt.Token) (any, error) { return []byte("secret-at-least-32-bytes-for-tests"), nil }, jwt.WithAudience(installTokenAudience))
	if err != nil || !parsed.Valid {
		t.Fatalf("install token invalid: %v", err)
	}
	bound, err := service.Bind(context.Background(), installToken, BindInput{DeviceName: "My Mac", Platform: "darwin", Arch: "arm64"})
	if err != nil || bound.GatewayID != "gateway-1" || bound.DeviceToken == "" {
		t.Fatalf("bound=%+v err=%v", bound, err)
	}
	wantHash := sha256.Sum256([]byte(bound.DeviceToken))
	if string(devices.lastHash) != string(wantHash[:]) || string(devices.lastHash) == bound.DeviceToken {
		t.Fatal("repository must receive only the device token hash")
	}
	if _, err := service.Bind(context.Background(), installToken, BindInput{Platform: "darwin", Arch: "arm64"}); !errors.Is(err, ErrInstallTokenUsed) {
		t.Fatalf("second exchange err=%v", err)
	}
}

type recordingRevokeNotifier struct {
	disconnected []string
}

func (r *recordingRevokeNotifier) Disconnect(_ context.Context, gatewayID string) error {
	r.disconnected = append(r.disconnected, gatewayID)
	return nil
}

func TestBindSupportsLinuxAndWindowsAndRejectsInvalidPlatformWithoutConsumingToken(t *testing.T) {
	tokens := &memoryTokens{}
	devices := &memoryDevices{}
	service, err := NewService("secret-at-least-32-bytes-for-tests", tokens, devices)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		platform string
		arch     string
	}{
		{platform: "linux", arch: "amd64"},
		{platform: "linux", arch: "arm64"},
		{platform: "windows", arch: "amd64"},
		{platform: "windows", arch: "arm64"},
	} {
		installToken, err := service.IssueInstallToken(context.Background(), "user-1")
		if err != nil {
			t.Fatal(err)
		}
		// Invalid platform must be rejected before consuming the install token.
		if _, err := service.Bind(context.Background(), installToken, BindInput{Platform: "freebsd", Arch: tc.arch}); !errors.Is(err, ErrInvalidBindInput) {
			t.Fatalf("expected ErrInvalidBindInput for freebsd, got %v", err)
		}
		bound, err := service.Bind(context.Background(), installToken, BindInput{DeviceName: tc.platform + "-box", Platform: tc.platform, Arch: tc.arch})
		if err != nil || bound.GatewayID == "" || bound.DeviceToken == "" {
			t.Fatalf("bind %s/%s failed: bound=%+v err=%v", tc.platform, tc.arch, bound, err)
		}
		// Replaying the same install token must fail.
		if _, err := service.Bind(context.Background(), installToken, BindInput{Platform: tc.platform, Arch: tc.arch}); !errors.Is(err, ErrInstallTokenUsed) {
			t.Fatalf("expected ErrInstallTokenUsed on replay for %s/%s, got %v", tc.platform, tc.arch, err)
		}
	}
}

func TestRevokeEnforcesOwnershipAndNotifiesDisconnect(t *testing.T) {
	tokens := &memoryTokens{}
	devices := &memoryDevices{}
	notifier := &recordingRevokeNotifier{}
	service, err := NewService("secret-at-least-32-bytes-for-tests", tokens, devices)
	if err != nil {
		t.Fatal(err)
	}
	service.SetRevokeNotifier(notifier)
	installToken, err := service.IssueInstallToken(context.Background(), "owner-1")
	if err != nil {
		t.Fatal(err)
	}
	bound, err := service.Bind(context.Background(), installToken, BindInput{DeviceName: "Linux Dev", Platform: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Revoke(context.Background(), "other-user", bound.GatewayID); !errors.Is(err, ErrDeviceForbidden) {
		t.Fatalf("expected ErrDeviceForbidden, got %v", err)
	}
	if len(notifier.disconnected) != 0 {
		t.Fatalf("forbidden revoke must not disconnect device: %+v", notifier.disconnected)
	}
	if _, err := service.Revoke(context.Background(), "owner-1", "missing-id"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("expected ErrDeviceNotFound, got %v", err)
	}
	revoked, err := service.Revoke(context.Background(), "owner-1", bound.GatewayID)
	if err != nil || !revoked.Revoked || revoked.GatewayID != bound.GatewayID {
		t.Fatalf("revoked=%+v err=%v", revoked, err)
	}
	if len(notifier.disconnected) != 1 || notifier.disconnected[0] != bound.GatewayID {
		t.Fatalf("expected disconnect notification for %s, got %+v", bound.GatewayID, notifier.disconnected)
	}
}
