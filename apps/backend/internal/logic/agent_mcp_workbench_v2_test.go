package logic

import (
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestV2WorkbenchCursorBindsUserColumnAndResources(t *testing.T) {
	req := &types.AgentWorkbenchBoardRequest{Status: "pending", ResourceTypes: []string{"mission", "bug"}}
	key := agentWorkbenchFingerprint("self", req)
	encoded := encodeAgentWorkbenchCursor(agentWorkbenchCursor{Fingerprint: key, Stage: 1, After: "id"})
	got, err := decodeAgentWorkbenchCursor(encoded, key)
	if err != nil || got.After != "id" {
		t.Fatalf("round trip %v %v", got, err)
	}
	if _, err = decodeAgentWorkbenchCursor(encoded, agentWorkbenchFingerprint("other", req)); err == nil {
		t.Fatal("cross-user cursor accepted")
	}
	req.ResourceTypes = []string{"work_item"}
	if _, err = decodeAgentWorkbenchCursor(encoded, agentWorkbenchFingerprint("self", req)); err == nil {
		t.Fatal("changed resource scope accepted")
	}
}
