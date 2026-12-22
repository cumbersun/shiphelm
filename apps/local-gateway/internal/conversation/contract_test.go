/**
 * @file apps/local-gateway/internal/conversation/contract_test.go
 * @module local-conversation
 * @description 证明 Gateway 直接消费共享 Platform WebSocket v1 契约 fixture，不维护私有副本。
 * @owner Snow-Web3-BE
 */
package conversation_test

import (
	"encoding/json"
	"testing"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestGatewayConsumesSharedDispatchContract(t *testing.T) {
	data, err := protocol.Fixture("run-dispatch")
	if err != nil {
		t.Fatal(err)
	}
	var envelope protocol.Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Type != protocol.TypeRunDispatch || envelope.RunID == "" {
		t.Fatalf("unexpected shared dispatch: %+v", envelope)
	}
}
