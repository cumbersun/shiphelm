/**
 * @file apps/backend/internal/handler/gateway_platform_ws_handler.go
 * @module backend/platform-ws-handler
 * @description 暴露 Gateway 主动连接的单一 Platform WebSocket v1 入口。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/svc"
)

func LocalGatewayPlatformWSHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx == nil || svcCtx.PlatformGatewayHub == nil {
			http.Error(w, "local gateway websocket unavailable", http.StatusServiceUnavailable)
			return
		}
		svcCtx.PlatformGatewayHub.Handler()(w, r)
	}
}
