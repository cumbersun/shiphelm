/**
 * @file apps/backend/internal/gatewaydevice/service.go
 * @module backend/gateway-device
 * @description 签发十分钟一次性安装 Token，兑换长期随机 device token，并只持久化 SHA-256。
 * @owner Snow-Web3-BE
 */
package gatewaydevice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const installTokenAudience = "codriver-gateway-bind"

var (
	ErrInstallTokenUsed   = errors.New("install token is invalid, expired, or already used")
	ErrBindingDisabled    = errors.New("gateway binding is unavailable")
	ErrRebindProofInvalid = errors.New("previous Gateway credentials are invalid or belong to another account")
	ErrInvalidBindInput   = errors.New("invalid gateway bind input")
	ErrDeviceNotFound     = errors.New("gateway device not found")
	ErrDeviceForbidden    = errors.New("gateway device belongs to another user")
)

func IsSupportedPlatform(platform string) bool {
	switch platform {
	case "linux", "windows", "darwin":
		return true
	default:
		return false
	}
}

func IsSupportedArch(arch string) bool {
	switch arch {
	case "amd64", "arm64":
		return true
	default:
		return false
	}
}

func ValidateBindInput(input BindInput) error {
	if !IsSupportedPlatform(input.Platform) || !IsSupportedArch(input.Arch) {
		return ErrInvalidBindInput
	}
	return nil
}

type RevokeNotifier interface {
	Disconnect(ctx context.Context, gatewayID string) error
}

type InstallTokenStore interface {
	Put(context.Context, string, string, int) error
	Consume(context.Context, string) (string, error)
}

type DeviceRepository interface {
	Bind(context.Context, string, BindInput, []byte) (Device, error)
	Authenticate(context.Context, string) (Device, error)
	Status(context.Context, string) (Status, error)
	ListByUser(context.Context, string) ([]DeviceSummary, error)
	Revoke(context.Context, string, string) (DeviceSummary, error)
}

type BindInput struct {
	PreviousDeviceToken string `json:"previous_device_token,omitempty"`
	DeviceName          string `json:"device_name"`
	Platform            string `json:"platform"`
	Arch                string `json:"arch"`
}

type Device struct {
	ID           string
	UserID       string
	DeviceName   string
	Platform     string
	Arch         string
	Version      string
	Protocol     int
	Capabilities []string
	Revoked      bool
	LastSeenAt   *time.Time
	LastBootID   *string
	ConnectionID *string
}

type Status struct {
	SetupProviders           []string   `json:"setup_providers,omitempty"`
	SupportsProviderSetupV1  bool       `json:"supports_provider_setup_v1"`
	BindingRevision          string     `json:"-"`
	SupportsPermissions      bool       `json:"supports_permissions"`
	SupportsAutoReview       bool       `json:"supports_auto_review"`
	GatewayID                string     `json:"gateway_id,omitempty"`
	Online                   bool       `json:"online"`
	Version                  string     `json:"version,omitempty"`
	SupportsConversationWSV1 bool       `json:"supports_conversation_ws_v1"`
	ProviderCapabilities     any        `json:"provider_capabilities"`
	LastSeenAt               *time.Time `json:"last_seen_at,omitempty"`
	UpgradeRequired          bool       `json:"upgrade_required"`
}

type DeviceSummary struct {
	GatewayID  string     `json:"gateway_id"`
	DeviceName string     `json:"device_name"`
	Platform   string     `json:"platform"`
	Arch       string     `json:"arch"`
	Version    string     `json:"version,omitempty"`
	Online     bool       `json:"online"`
	Revoked    bool       `json:"revoked"`
	BoundAt    time.Time  `json:"bound_at"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type BindResult struct {
	UserID      string `json:"user_id"`
	GatewayID   string `json:"gateway_id"`
	DeviceToken string `json:"device_token"`
}

type installClaims struct {
	UserID string `json:"user_id"`
	jwt.RegisteredClaims
}

type Service struct {
	secret         []byte
	tokens         InstallTokenStore
	devices        DeviceRepository
	revokeNotifier RevokeNotifier
}

func NewService(secret string, tokens InstallTokenStore, devices DeviceRepository) (*Service, error) {
	if secret == "" || tokens == nil || devices == nil {
		return nil, ErrBindingDisabled
	}
	return &Service{secret: []byte(secret), tokens: tokens, devices: devices}, nil
}

func (s *Service) SetRevokeNotifier(notifier RevokeNotifier) {
	if s != nil {
		s.revokeNotifier = notifier
	}
}

func (s *Service) IssueInstallToken(ctx context.Context, userID string) (string, error) {
	now := time.Now().UTC()
	jti := uuid.NewString()
	claims := installClaims{UserID: userID, RegisteredClaims: jwt.RegisteredClaims{Issuer: "codriver-backend", Subject: userID, Audience: jwt.ClaimStrings{installTokenAudience}, ID: jti, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(10 * time.Minute))}}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return "", err
	}
	if err := s.tokens.Put(ctx, jti, userID, 600); err != nil {
		return "", err
	}
	return signed, nil
}

func (s *Service) Bind(ctx context.Context, token string, input BindInput) (BindResult, error) {
	if err := ValidateBindInput(input); err != nil {
		return BindResult{}, err
	}
	claims := &installClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(candidate *jwt.Token) (any, error) {
		if candidate.Method != jwt.SigningMethodHS256 {
			return nil, ErrInstallTokenUsed
		}
		return s.secret, nil
	}, jwt.WithIssuer("codriver-backend"), jwt.WithAudience(installTokenAudience))
	if err != nil || !parsed.Valid || claims.ID == "" || claims.UserID == "" {
		return BindResult{}, ErrInstallTokenUsed
	}
	userID, err := s.tokens.Consume(ctx, claims.ID)
	if err != nil || userID != claims.UserID {
		return BindResult{}, ErrInstallTokenUsed
	}
	plain := make([]byte, 32)
	if _, err := rand.Read(plain); err != nil {
		return BindResult{}, err
	}
	deviceToken := base64.RawURLEncoding.EncodeToString(plain)
	hash := sha256.Sum256([]byte(deviceToken))
	device, err := s.devices.Bind(ctx, userID, input, hash[:])
	if err != nil {
		return BindResult{}, err
	}
	return BindResult{UserID: userID, GatewayID: device.ID, DeviceToken: deviceToken}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (Device, error) {
	return s.devices.Authenticate(ctx, token)
}

func (s *Service) Status(ctx context.Context, userID string) (Status, error) {
	return s.devices.Status(ctx, userID)
}

func (s *Service) ListByUser(ctx context.Context, userID string) ([]DeviceSummary, error) {
	if s == nil || s.devices == nil || strings.TrimSpace(userID) == "" {
		return nil, ErrBindingDisabled
	}
	return s.devices.ListByUser(ctx, strings.TrimSpace(userID))
}

func (s *Service) Revoke(ctx context.Context, userID, deviceID string) (DeviceSummary, error) {
	if s == nil || s.devices == nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(deviceID) == "" {
		return DeviceSummary{}, ErrBindingDisabled
	}
	revoked, err := s.devices.Revoke(ctx, strings.TrimSpace(userID), strings.TrimSpace(deviceID))
	if err != nil {
		return DeviceSummary{}, err
	}
	if s.revokeNotifier != nil && revoked.GatewayID != "" {
		_ = s.revokeNotifier.Disconnect(ctx, revoked.GatewayID)
	}
	return revoked, nil
}
