package handler

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func setupOriginAllowed(svcCtx *svc.ServiceContext, origin string) bool {
	origins, err := protocol.NormalizeConversationOrigins(svcCtx.Conf().Gateway.ConversationAllowedOrigins)
	return err == nil && slices.Contains(origins, origin)
}

func decodeSetupPayload(w http.ResponseWriter, r *http.Request, value any) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return io.ErrUnexpectedEOF
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		if err != nil {
			return err
		}
		return io.ErrUnexpectedEOF
	}
	return nil
}

func PostLocalGatewaySetupTicketHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if userID == "" {
			writeExecutionError(r, w, 401, "unauthorized", "请先登录")
			return
		}
		origin := r.Header.Get("Origin")
		if !setupOriginAllowed(svcCtx, origin) {
			writeExecutionError(r, w, 403, "invalid_origin", "不允许的页面来源")
			return
		}
		var req struct {
			GatewayID string `json:"gateway_id"`
			Provider  string `json:"provider"`
		}
		if decodeSetupPayload(w, r, &req) != nil {
			writeExecutionError(r, w, 400, "invalid_payload", "无效的准备请求")
			return
		}
		if svcCtx.GatewaySetupTickets == nil || !slices.Contains(svcCtx.Conf().Gateway.ProviderSetupProviders, req.Provider) {
			writeExecutionError(r, w, 503, "provider_setup_disabled", "该工具暂未开放自动准备")
			return
		}
		ticket, err := svcCtx.GatewaySetupTickets.Issue(r.Context(), userID, req.GatewayID, req.Provider, origin)
		if err != nil {
			writeExecutionError(r, w, 409, "setup_unavailable", "请确认本机已绑定、在线并支持工具准备")
			return
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: ticket})
	}
}

func PostLocalGatewaySetupTicketConsumeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req struct {
			Ticket   string `json:"ticket"`
			Provider string `json:"provider"`
			Origin   string `json:"origin"`
		}
		if decodeSetupPayload(w, r, &req) != nil {
			writeExecutionError(r, w, 400, "invalid_payload", "无效的准备凭证请求")
			return
		}
		if svcCtx.GatewaySetupTickets == nil || !slices.Contains(svcCtx.Conf().Gateway.ProviderSetupProviders, req.Provider) {
			writeExecutionError(r, w, 503, "provider_setup_disabled", "该工具暂未开放自动准备")
			return
		}
		authorization := r.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, "Bearer ") || !setupOriginAllowed(svcCtx, req.Origin) {
			writeExecutionError(r, w, 401, "invalid_setup_ticket", "准备凭证无效或已过期")
			return
		}
		grant, err := svcCtx.GatewaySetupTickets.Consume(r.Context(), req.Ticket, strings.TrimPrefix(authorization, "Bearer "), req.Provider, req.Origin)
		if err != nil {
			writeExecutionError(r, w, 401, "invalid_setup_ticket", "准备凭证无效或已过期")
			return
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: grant})
	}
}
