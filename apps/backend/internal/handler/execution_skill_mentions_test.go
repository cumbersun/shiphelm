package handler

import (
	"context"
	"encoding/json"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkflowSkillMentionMetadata(t *testing.T) {
	h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
		return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
			return lc.InstructionSnapshot{ID: id, Name: id, Package: &protocol.SkillRef{SkillID: id, Version: "1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: id}}, nil
		}
	}}
	var selection lc.RequestSelection
	if err := json.Unmarshal([]byte(`{"skill_ids":["manual"],"skill_mentions":[{"skill_id":"manual","offset":4}]}`), &selection); err != nil {
		t.Fatal(err)
	}
	got, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", we.Node{SkillIDs: []string{"fixed"}}, selection)
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Selection lc.RequestSelection `json:"selection"`
	}
	if err = json.Unmarshal(got.Meta, &meta); err != nil {
		t.Fatal(err)
	}
	if len(meta.Selection.SkillMentions) != 1 || meta.Selection.SkillMentions[0].Offset != 4 || len(meta.Selection.SkillIDs) != 1 || meta.Selection.SkillIDs[0] != "manual" {
		t.Fatalf("lost user selection: %s", got.Meta)
	}
}
