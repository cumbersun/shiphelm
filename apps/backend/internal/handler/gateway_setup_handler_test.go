package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type setupHTTPDevices struct{ installDeviceRepository }

func (setupHTTPDevices) Status(context.Context, string) (gatewaydevice.Status, error) {
	return gatewaydevice.Status{GatewayID: "gateway-1", Online: true, SupportsProviderSetupV1: true}, nil
}
func (setupHTTPDevices) Authenticate(context.Context, string) (gatewaydevice.Device, error) {
	return gatewaydevice.Device{ID: "gateway-1", UserID: "user-1"}, nil
}

func TestGatewaySetupHTTPOriginRolloutAndExchange(t *testing.T) {
	r := miniredis.RunT(t)
	service := gatewaydevice.NewSetupTicketService(gatewaydevice.NewRedisSetupTicketStore(redis.MustNewRedis(redis.RedisConf{Host: r.Addr(), Type: "node"}), "test"), setupHTTPDevices{})
	svcCtx := &svc.ServiceContext{GatewaySetupTickets: service, Config: config.Config{Gateway: config.GatewayConf{ProviderSetupProviders: []string{"codex"}, ConversationAllowedOrigins: []string{"https://app.example.com"}}}}
	issue := PostLocalGatewaySetupTicketHandler(svcCtx)
	request := func(origin, provider string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/execution/local-gateway/setup-ticket", strings.NewReader(`{"gateway_id":"gateway-1","provider":"`+provider+`"}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		w := httptest.NewRecorder()
		issue(w, req)
		return w
	}
	for _, origin := range []string{"", "null", "https://evil.example.com"} {
		if got := request(origin, "codex"); got.Code != http.StatusForbidden {
			t.Fatalf("origin=%q status=%d", origin, got.Code)
		}
	}
	if got := request("https://app.example.com", "cursor"); got.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled provider status=%d", got.Code)
	}
	w := request("https://app.example.com", "codex")
	var issued struct {
		Data gatewaydevice.SetupTicket `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &issued) != nil || issued.Data.Ticket == "" {
		t.Fatalf("issue status=%d", w.Code)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("ticket may be cached")
	}
	req := httptest.NewRequest("POST", "/internal/v1/local-gateways/setup-ticket/consume", strings.NewReader(`{"ticket":"`+issued.Data.Ticket+`","provider":"codex","origin":"https://app.example.com"}`))
	req.Header.Set("Authorization", "Bearer device-proof")
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	PostLocalGatewaySetupTicketConsumeHandler(svcCtx)(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"user_id":"user-1"`) || strings.Contains(w.Body.String(), issued.Data.Ticket) {
		t.Fatalf("consume status=%d", w.Code)
	}
}
