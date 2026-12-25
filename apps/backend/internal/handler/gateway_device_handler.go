/**
 * @file apps/backend/internal/handler/gateway_device_handler.go
 * @module backend/gateway-device-http
 * @description 本地 Gateway 状态、十分钟一次性安装 Token 和内部单次绑定 HTTP 入口。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func GetLocalGatewayStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if svcCtx.GatewayDevices == nil || strings.TrimSpace(userID) == "" {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_status_unavailable", "gateway status unavailable")
			return
		}
		status, err := svcCtx.GatewayDevices.Status(r.Context(), userID)
		if err != nil {
			writeExecutionError(r, w, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
		if svcCtx.GatewaySetupTickets != nil && status.SupportsProviderSetupV1 {
			status.SetupProviders = svcCtx.Conf().Gateway.ProviderSetupProviders
		}
		status.SupportsProviderSetupV1 = status.SupportsProviderSetupV1 && len(status.SetupProviders) > 0
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: status})
	}
}

func PostLocalGatewayInstallTokenHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if svcCtx.GatewayDevices == nil || strings.TrimSpace(userID) == "" {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_binding_unavailable", "gateway binding unavailable")
			return
		}
		gatewayConfig := svcCtx.Conf().Gateway
		backendURL := strings.TrimSpace(gatewayConfig.ConversationBackendURL)
		if backendURL == "" {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_backend_url_unconfigured", "gateway backend URL is not configured")
			return
		}
		gatewayID := ""
		if r.URL.Query().Get("switch_environment") == "1" {
			if gatewayEnvironmentConfig(gatewayConfig) == nil {
				writeExecutionError(r, w, http.StatusConflict, "environment_switch_unavailable", "当前环境暂不支持一键连接")
				return
			}
			status, err := svcCtx.GatewayDevices.Status(r.Context(), userID)
			if err != nil {
				writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_status_unavailable", "无法确认当前账号绑定状态，请重试")
				return
			}
			gatewayID = status.GatewayID
		}
		token, err := svcCtx.GatewayDevices.IssueInstallToken(r.Context(), userID)
		if err != nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_binding_unavailable", "gateway binding unavailable")
			return
		}
		executable := "codriver-gateway"
		if configured := strings.TrimSpace(gatewayConfig.BindExecutable); configured != "" {
			executable = shellQuote(configured)
		}
		command := fmt.Sprintf("%s service bind --backend-url %s --bind-token %s", executable, shellQuote(strings.TrimRight(backendURL, "/")), shellQuote(token))
		if configFile := strings.TrimSpace(gatewayConfig.BindConfigFile); configFile != "" {
			command += " -f " + shellQuote(configFile)
		}
		data := map[string]string{"install_token": token, "install_command": command}
		if r.URL.Query().Get("switch_environment") == "1" {
			data["gateway_id"] = gatewayID
		}
		if gatewayConfig.BindConfigFile == "" {
			data["backend_url"] = strings.TrimRight(backendURL, "/")
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: data})
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func PostLocalGatewayBindHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		if svcCtx == nil || svcCtx.GatewayDevices == nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_binding_unavailable", "gateway binding unavailable")
			return
		}
		var req struct {
			InstallToken string `json:"install_token"`
			gatewaydevice.BindInput
		}
		if decodeBody(r, &req) != nil || strings.TrimSpace(req.InstallToken) == "" || gatewaydevice.ValidateBindInput(req.BindInput) != nil {
			writeExecutionError(r, w, http.StatusBadRequest, "invalid_payload", "invalid gateway bind request")
			return
		}
		result, err := svcCtx.GatewayDevices.Bind(r.Context(), req.InstallToken, req.BindInput)
		if err != nil {
			if errors.Is(err, gatewaydevice.ErrInvalidBindInput) {
				writeExecutionError(r, w, http.StatusBadRequest, "invalid_payload", "invalid gateway bind request")
				return
			}
			if errors.Is(err, gatewaydevice.ErrRebindProofInvalid) {
				writeExecutionError(r, w, http.StatusConflict, "gateway_rebind_proof_invalid", "本机原绑定凭据已失效或不属于当前账号；未替换设备绑定，请确认账号和环境")
				return
			}
			writeExecutionError(r, w, http.StatusUnauthorized, "invalid_install_token", "install token invalid or already used")
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusCreated, executionResponse{Code: 201, Message: "success", Data: result})
	}
}

func ListLocalGatewayDevicesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		userID = strings.TrimSpace(userID)
		if userID == "" {
			writeExecutionError(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if svcCtx == nil || svcCtx.GatewayDevices == nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_devices_unavailable", "gateway devices unavailable")
			return
		}
		items, err := svcCtx.GatewayDevices.ListByUser(r.Context(), userID)
		if err != nil {
			writeExecutionError(r, w, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
		if items == nil {
			items = []gatewaydevice.DeviceSummary{}
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{
			Code:    200,
			Message: "success",
			Data: map[string]any{
				"items": items,
				"total": len(items),
			},
		})
	}
}

func RevokeLocalGatewayDeviceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		userID = strings.TrimSpace(userID)
		if userID == "" {
			writeExecutionError(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if svcCtx == nil || svcCtx.GatewayDevices == nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_devices_unavailable", "gateway devices unavailable")
			return
		}
		deviceID := strings.TrimSpace(pathvar.Vars(r)["device_id"])
		if deviceID == "" {
			writeExecutionError(r, w, http.StatusBadRequest, "invalid_payload", "device_id is required")
			return
		}
		revoked, err := svcCtx.GatewayDevices.Revoke(r.Context(), userID, deviceID)
		if err != nil {
			switch {
			case errors.Is(err, gatewaydevice.ErrDeviceForbidden):
				writeExecutionError(r, w, http.StatusForbidden, "gateway_device_forbidden", "gateway device belongs to another user")
			case errors.Is(err, gatewaydevice.ErrDeviceNotFound):
				writeExecutionError(r, w, http.StatusNotFound, "gateway_device_not_found", "gateway device not found")
			default:
				writeExecutionError(r, w, http.StatusInternalServerError, "internal_error", "internal server error")
			}
			return
		}
		if svcCtx.PlatformGatewayHub != nil && revoked.GatewayID != "" {
			_ = svcCtx.PlatformGatewayHub.Disconnect(r.Context(), revoked.GatewayID)
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: revoked})
	}
}
