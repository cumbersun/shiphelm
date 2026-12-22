package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestSelectedMaterialsFrozen(t *testing.T) {
	calls := 0
	resolver := func(_ context.Context, id string) (Material, error) {
		calls++
		if id == "denied" {
			return Material{}, errors.New("forbidden")
		}
		return Material{ID: id, Name: "任务说明", Content: "original body", Version: "v1"}, nil
	}
	p, err := AppendMaterials(context.Background(), PreparedRequestContext{Prompt: "user prompt", Meta: json.RawMessage(`{}`)}, []string{"task", "task"}, resolver)
	if err != nil || calls != 1 || !strings.Contains(p.Prompt, "original body") || !strings.Contains(p.Prompt, "user prompt") {
		t.Fatal(p, err, calls)
	}
	if strings.Contains(string(p.Meta), "original body") || !strings.Contains(string(p.Meta), "digest") {
		t.Fatal("message metadata leaked body or lost digest")
	}
	if _, err = AppendMaterials(context.Background(), p, []string{"denied"}, resolver); err == nil {
		t.Fatal("unauthorized material accepted")
	}
	if _, err = AppendMaterials(context.Background(), p, []string{"big"}, func(context.Context, string) (Material, error) {
		return Material{Content: strings.Repeat("a", 128*1024+1)}, nil
	}); err == nil {
		t.Fatal("oversized accepted")
	}
}

func TestWorkflowMaterialsDoNotTruncateAtEight(t *testing.T) {
	ids := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}
	resolve := func(_ context.Context, id string) (Material, error) {
		return Material{ID: id, Content: "reference"}, nil
	}
	if _, err := AppendMaterials(context.Background(), PreparedRequestContext{}, ids, resolve); err == nil {
		t.Fatal("direct-chat limit changed")
	}
	p, err := AppendWorkflowMaterials(context.Background(), PreparedRequestContext{}, ids, resolve)
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Materials []Material `json:"materials"`
	}
	json.Unmarshal(p.Meta, &meta)
	if len(meta.Materials) != 9 {
		t.Fatalf("truncated: %d", len(meta.Materials))
	}
}
