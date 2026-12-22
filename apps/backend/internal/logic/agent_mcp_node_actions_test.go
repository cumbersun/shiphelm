package logic

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestV3NodeActionInputRequiresSnapshotAndExplicitReason(t *testing.T) {
	for _, a := range []types.AgentNodeTransitionArguments{{RequirementID: "r", NodeID: "n", Transition: "rollback"}, {RequirementID: "r", NodeID: "n", Transition: "own_part"}} {
		b, _ := json.Marshal(a)
		if _, e := decodeAgentNodeTransitionArguments(b); !errors.Is(e, ErrAgentValidation) {
			t.Fatal("unversioned action accepted", e)
		}
	}
	if !IsAgentRequirementNodeSection("node_rollback_preview") {
		t.Fatal("rollback preview missing")
	}
}
