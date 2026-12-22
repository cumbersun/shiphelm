/**
 * @file apps/backend/internal/pkg/localconversationcontract/contract_test.go
 * @module backend/local-conversation-contract
 * @description 证明 Backend 直接消费共享 Platform WebSocket v1 契约 fixture，不维护私有副本。
 * @owner Snow-Web3-BE
 */
package localconversationcontract_test

import (
	"encoding/json"
	"testing"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestBackendConsumesSharedEventContract(t *testing.T) {
	data, err := protocol.Fixture("run-events")
	if err != nil {
		t.Fatal(err)
	}
	var envelope protocol.Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Type != protocol.TypeRunEvents || envelope.RunID == "" {
		t.Fatalf("unexpected shared events envelope: %+v", envelope)
	}
}
