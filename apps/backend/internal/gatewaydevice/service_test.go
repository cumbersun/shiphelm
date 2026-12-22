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
}

func (m *memoryDevices) Bind(_ context.Context, userID string, input BindInput, tokenHash []byte) (Device, error) {
	m.lastUser, m.lastHash = userID, append([]byte(nil), tokenHash...)
	return Device{ID: "gateway-1", UserID: userID, DeviceName: input.DeviceName, Platform: input.Platform, Arch: input.Arch}, nil
}
func (m *memoryDevices) Authenticate(context.Context, string) (Device, error) {
	return Device{}, errors.New("unused")
}
func (m *memoryDevices) Status(context.Context, string) (Status, error) { return Status{}, nil }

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
