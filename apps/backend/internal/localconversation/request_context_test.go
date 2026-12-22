package localconversation

import (
	"context"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strings"
	"testing"
)

func TestRequestContextSnapshot(t *testing.T) {
	calls := []string{}
	resolve := func(_ context.Context, kind, id string) (InstructionSnapshot, error) {
		calls = append(calls, kind+":"+id)
		if id == "private" {
			return InstructionSnapshot{}, errors.New("forbidden")
		}
		if kind == "skill" {
			return InstructionSnapshot{ID: id, Name: kind, Package: &protocol.SkillRef{SkillID: id, Version: "1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}}, nil
		}
		return InstructionSnapshot{ID: id, Name: kind, Version: "v1", Content: "instruction " + id}, nil
	}
	result, err := ResolveRequestContext(context.Background(), "write a document", RequestSelection{AgentID: "agent", SkillIDs: []string{"skill", "skill"}}, resolve)
	if err != nil || len(calls) != 2 || !strings.Contains(result.Prompt, "instruction agent") || len(result.Skills) != 1 || !strings.HasSuffix(result.Prompt, "write a document") {
		t.Fatalf("snapshot=%+v calls=%v err=%v", result, calls, err)
	}
	if !strings.Contains(string(result.Meta), `"agent"`) || !strings.Contains(string(result.Meta), `"skill"`) {
		t.Fatalf("missing selection metadata: %s", result.Meta)
	}
	if _, err := ResolveRequestContext(context.Background(), "hello", RequestSelection{SkillIDs: []string{"private"}}, resolve); err == nil {
		t.Fatal("unauthorized skill accepted")
	}
	plain, err := ResolveRequestContext(context.Background(), "hello", RequestSelection{}, nil)
	if err != nil || plain.Prompt != "hello" || PermissionMode(plain.Agent) != "ask" {
		t.Fatalf("plain message changed: %+v %v", plain, err)
	}
}

func TestRequestContextImageOnlyAndValidation(t *testing.T) {
	ref := protocol.ImageRef{ID: strings.Repeat("a", 64), GatewayID: "gateway", Name: "image.png", MIMEType: "image/png", SizeBytes: 100}
	result, err := ResolveRequestContext(context.Background(), "", RequestSelection{Images: []protocol.ImageRef{ref}}, nil)
	if err != nil || !strings.Contains(string(result.Meta), ref.ID) || len(result.Images) != 1 {
		t.Fatalf("image-only metadata missing %+v %v", result, err)
	}
	ref.ID = "/etc/passwd"
	if _, err := ResolveRequestContext(context.Background(), "", RequestSelection{Images: []protocol.ImageRef{ref}}, nil); err == nil {
		t.Fatal("arbitrary local path accepted")
	}
}

func TestRequestContextRejectsOversizedInstructions(t *testing.T) {
	_, err := ResolveRequestContext(context.Background(), "hello", RequestSelection{AgentID: "large"}, func(context.Context, string, string) (InstructionSnapshot, error) {
		return InstructionSnapshot{Content: strings.Repeat("x", 300000)}, nil
	})
	if err == nil {
		t.Fatal("unbounded instructions accepted")
	}
}

func TestRequestContextOmitsEmptyUserHeading(t *testing.T) {
	resolve := func(context.Context, string, string) (InstructionSnapshot, error) {
		return InstructionSnapshot{ID: "a", Name: "agent", Content: "configured instruction"}, nil
	}
	for _, content := range []string{"", "  ", "user input"} {
		p, err := ResolveRequestContext(context.Background(), content, RequestSelection{AgentID: "a"}, resolve)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(p.Prompt, "## Current user request") != (strings.TrimSpace(content) != "") || !strings.Contains(p.Prompt, "configured instruction") {
			t.Fatal(p.Prompt)
		}
	}
}
