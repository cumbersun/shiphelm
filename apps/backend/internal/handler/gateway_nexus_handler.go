package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/zeromicro/go-zero/core/logx"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func PostLocalGatewayNexusConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return localGatewayNexusConfigHandler(svcCtx, false)
}

// GetLocalGatewayNexusConfigHandler reports environment metadata without issuing credentials.
func GetLocalGatewayNexusConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return localGatewayNexusConfigHandler(svcCtx, true)
}

func gatewayNexusEnvironment(cfg config.NexusConf) (*protocol.NexusMCPConfig, error) {
	if cfg.Enabled != nil && !*cfg.Enabled {
		return &protocol.NexusMCPConfig{Enabled: cfg.Enabled}, nil
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = strings.TrimSpace(cfg.URL)
	}
	if base == "" {
		return nil, errors.New("Nexus environment unavailable")
	}
	endpoint := strings.TrimSpace(cfg.MCPURL)
	if endpoint == "" {
		endpoint = strings.TrimRight(base, "/") + "/mcp"
	}
	result := &protocol.NexusMCPConfig{URL: endpoint}
	return result, result.Validate()
}

func localGatewayNexusConfigHandler(svcCtx *svc.ServiceContext, metadataOnly bool) http.HandlerFunc {
	return gatewayNexusHandler(func(ctx context.Context, token string) (gatewaydevice.Device, error) {
		if svcCtx == nil || svcCtx.GatewayDevices == nil {
			return gatewaydevice.Device{}, errors.New("gateway unavailable")
		}
		return svcCtx.GatewayDevices.Authenticate(ctx, token)
	}, func(ctx context.Context, userID string) (*protocol.NexusMCPConfig, error) {
		cfg := svcCtx.Conf().Nexus
		if metadataOnly {
			return gatewayNexusEnvironment(cfg)
		}
		if cfg.Enabled != nil && !*cfg.Enabled {
			return &protocol.NexusMCPConfig{Enabled: cfg.Enabled}, nil
		}
		base := strings.TrimSpace(cfg.BaseURL)
		if base == "" {
			base = strings.TrimSpace(cfg.URL)
		}
		if base == "" {
			logx.WithContext(ctx).Error("[nexus-mcp] stage=config reason=missing_base_url")
			return nil, errors.New("Nexus unavailable")
		}
		login, err := logic.NewNexusKnowledgeAPILogic(ctx, svcCtx).GenerateCLILoginToken(userID)
		if err != nil {
			reason := "user_lookup_or_signing_failed"
			if errors.Is(err, logic.ErrCLILoginConfigMissing) {
				reason = "missing_kid_audience_or_private_key"
			}
			if errors.Is(err, logic.ErrCLILoginUserNotFound) {
				reason = "user_not_found_or_missing_user_key"
			}
			logx.WithContext(ctx).Errorf("[nexus-mcp] stage=login_token reason=%s", reason)
			return nil, err
		}
		return nexus.FetchPersonalMCPConfig(ctx, &http.Client{Timeout: 15 * time.Second}, base, login.LoginToken)
	})
}

func gatewayNexusHandler(authenticate func(context.Context, string) (gatewaydevice.Device, error), fetch func(context.Context, string) (*protocol.NexusMCPConfig, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")) == "" {
			http.Error(w, "unauthorized", 401)
			return
		}
		device, err := authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")))
		if err != nil || device.UserID == "" || device.Revoked {
			http.Error(w, "unauthorized", 401)
			return
		}
		started := time.Now()
		cfg, err := fetch(r.Context(), device.UserID)
		if err != nil || cfg.Validate() != nil {
			stage := "fetch"
			if err == nil {
				stage = "validate"
			}
			// Detailed safe exchange errors are logged at the dependency boundary.
			logx.WithContext(r.Context()).Errorf("[nexus-mcp] stage=%s status=503 duration_ms=%d", stage, time.Since(started).Milliseconds())
			http.Error(w, "Nexus MCP unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cfg)
	}
}
