package localconversation

import (
	"context"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strings"
	"testing"
)

func TestSelectedSkillFreezesPackageNotInstructionBody(t *testing.T) {
	ref := protocol.SkillRef{SkillID: "skill", Version: "4", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "immutable-object"}
	got, err := ResolveRequestContext(context.Background(), "hello", RequestSelection{SkillIDs: []string{"skill", "skill"}}, func(context.Context, string, string) (InstructionSnapshot, error) {
		return InstructionSnapshot{ID: "skill", Name: "Demo", Package: &ref}, nil
	})
	if err != nil || len(got.Skills) != 1 || got.Skills[0] != ref || strings.Contains(got.Prompt, "SKILL.md") {
		t.Fatalf("package not frozen: %+v %v", got, err)
	}
	if !strings.Contains(string(got.Meta), "immutable-object") {
		t.Fatalf("metadata missing: %s", got.Meta)
	}
}

func TestSkillBodyIsNotPackageFallback(t *testing.T) {
	_, err := ResolveRequestContext(context.Background(), "hello", RequestSelection{SkillIDs: []string{"skill"}}, func(context.Context, string, string) (InstructionSnapshot, error) {
		return InstructionSnapshot{ID: "skill", Content: "body without package"}, nil
	})
	if err == nil {
		t.Fatal("silently fell back to body")
	}
}
