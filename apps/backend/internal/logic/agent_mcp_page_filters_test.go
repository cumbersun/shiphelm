package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestMountedViewPreservesFixedScopeAndSource(t *testing.T) {
	view := &QueryViewEntity{Entity: "bug", SpaceID: "host", Management: &queryviews.Settings{ViewType: "fixed", ItemIDs: []string{"only-this"}, SourceSpaceIDs: []string{"one", "two"}}}
	req := &QuerySearchRequest{}
	input := &types.AgentEffectiveView{Filter: json.RawMessage(`{"field":"keyword","operator":"contains","value":"x"}`), Sort: json.RawMessage(`[{"key":"id","direction":"asc"}]`)}
	if err := applyAgentViewSnapshot(req, view, input); err != nil {
		t.Fatal(err)
	}
	if len(req.SpaceIDs) != 2 || req.SpaceID != "" || len(req.Filter.Children) != 2 || req.Filter.Children[1].Field != "id" || req.Sort[0].Key != "id" {
		t.Fatalf("wrong scope %+v", req)
	}
}
