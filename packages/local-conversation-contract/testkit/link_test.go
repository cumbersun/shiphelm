/**
 * @file packages/local-conversation-contract/testkit/link_test.go
 * @module local-conversation-contract/testkit
 * @description 验证 Fake Platform WebSocket 可注入断线、重复帧、ACK 丢失和连接替换。
 * @owner Snow-Web3-BE
 */
package testkit

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestScriptedLinkFaults(t *testing.T) {
	ctx := context.Background()
	link := NewScriptedLink()
	link.DropNext(protocol.TypeRunEventsAck)
	if err := link.ServerSend(ctx, protocol.Envelope{Type: protocol.TypeRunEventsAck}); err != nil {
		t.Fatal(err)
	}
	if _, err := link.GatewayReceive(ctx); !errors.Is(err, ErrFrameDropped) {
		t.Fatalf("receive error = %v, want ErrFrameDropped", err)
	}

	dispatch := protocol.Envelope{Type: protocol.TypeRunDispatch, RunID: "run-1"}
	link.DuplicateNext(protocol.TypeRunDispatch)
	if err := link.ServerSend(ctx, dispatch); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := link.GatewayReceive(ctx)
		if err != nil || got.RunID != "run-1" {
			t.Fatalf("duplicate %d = %+v, %v", i, got, err)
		}
	}

	link.ReplaceConnection("connection-2")
	if err := link.GatewaySend(ctx, protocol.Envelope{ConnectionID: "connection-1"}); !errors.Is(err, ErrStaleConnection) {
		t.Fatalf("stale send error = %v", err)
	}
	link.Disconnect()
	if err := link.ServerSend(ctx, dispatch); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("disconnected send error = %v", err)
	}
}
