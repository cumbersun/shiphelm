/**
 * @file apps/local-gateway/internal/conversation/platformclient/client_test.go
 * @module local-gateway/conversation/platform-client
 * @description 验证 Backend URL 到固定 Platform WS 端点的安全映射。
 * @owner Snow-Web3-BE
 */
package platformclient

import (
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"slices"
	"testing"
	"time"
)

func TestWebsocketURLUsesFixedInternalEndpoint(t *testing.T) {
	for input, want := range map[string]string{
		"https://backend.example/api": "wss://backend.example/internal/v1/local-gateways/ws",
		"http://127.0.0.1:9090":       "ws://127.0.0.1:9090/internal/v1/local-gateways/ws",
	} {
		got, err := websocketURL(input)
		if err != nil || got != want {
			t.Fatalf("input=%s got=%s want=%s err=%v", input, got, want, err)
		}
	}
}

func TestReconnectDelayAddsBoundedJitter(t *testing.T) {
	base := 30 * time.Second
	for range 100 {
		got := reconnectDelay(base)
		if got < base || got >= 36*time.Second {
			t.Fatalf("delay %s outside [30s,36s)", got)
		}
	}
}

func TestCursorCapabilitiesAreProviderSpecific(t *testing.T) {
	for _, modes := range [][]string{nil, {"ask"}, {"ask", "auto"}, {"ask", "full"}, {"ask", "auto", "full"}} {
		c := &Client{config: Config{Capabilities: []protocol.ProviderCapability{{Provider: "cursor", Available: true, PermissionModes: modes}}}}
		got := c.executionCapabilities()
		if slices.Contains(got, protocol.CursorAutoReviewCapability) != slices.Contains(modes, "auto") || slices.Contains(got, protocol.CursorFullAccessCapability) != slices.Contains(modes, "full") || slices.Contains(got, protocol.AutoReviewCapability) {
			t.Fatalf("%v: %v", modes, got)
		}
	}
}
