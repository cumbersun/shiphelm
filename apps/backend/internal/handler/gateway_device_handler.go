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
		if svcCtx.GatewayDevices == nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_binding_unavailable", "gateway binding unavailable")
			return
		}
		var req struct {
			InstallToken string `json:"install_token"`
			gatewaydevice.BindInput
		}
		if decodeBody(r, &req) != nil || req.InstallToken == "" || req.Platform != "darwin" || (req.Arch != "arm64" && req.Arch != "amd64") {
			writeExecutionError(r, w, http.StatusBadRequest, "invalid_payload", "invalid gateway bind request")
			return
		}
		result, err := svcCtx.GatewayDevices.Bind(r.Context(), req.InstallToken, req.BindInput)
		if err != nil {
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
