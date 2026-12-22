package provider

import (
	"context"
	"testing"
)

func TestCodexTurnSelectedSkill(t *testing.T) {
	items := codexTurnInput(RunInput{Prompt: "test", Skills: []SkillInput{{Name: "demo", Path: "/isolated/skill-cache/demo/SKILL.md"}}})
	if len(items) != 2 || items[1]["type"] != "skill" || items[1]["name"] != "demo" || items[1]["path"] != "/isolated/skill-cache/demo/SKILL.md" {
		t.Fatalf("missing native input: %v", items)
	}
}

func TestCodexAdapterRegistersOnlySelectedSkillRoot(t *testing.T) {
	a := newCodexAdapter(codexHelperFactory("selected-skill"))
	h, err := a.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "test", Skills: []SkillInput{{Name: "demo", Path: "/isolated/selected/SKILL.md"}}}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-h.Done
	if result.Err != nil {
		t.Fatal(result.Err)
	}
}
