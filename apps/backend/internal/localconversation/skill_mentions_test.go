package localconversation

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strings"
	"testing"
)

func TestSkillMentionJSONRoundTrip(t *testing.T) {
	var selection RequestSelection
	if err := json.Unmarshal([]byte(`{"skill_ids":["s"],"skill_mentions":[{"skill_id":"s","offset":4}]}`), &selection); err != nil {
		t.Fatal(err)
	}
	ref := protocol.SkillRef{SkillID: "s", Version: "1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}
	got, err := ResolveRequestContext(context.Background(), "按😀照 后文", selection, func(context.Context, string, string) (InstructionSnapshot, error) {
		return InstructionSnapshot{ID: "s", Name: "Skill", Package: &ref}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Selection map[string]json.RawMessage `json:"selection"`
	}
	if err = json.Unmarshal(got.Meta, &meta); err != nil {
		t.Fatal(err)
	}
	if string(meta.Selection["skill_mentions"]) != `[{"skill_id":"s","offset":4}]` {
		t.Fatalf("mention position lost: %s", got.Meta)
	}
	if strings.Contains(got.Prompt, "skill_mentions") {
		t.Fatal("display metadata leaked into prompt")
	}
}
