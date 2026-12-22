package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestRequestContextAgentSkills(t *testing.T) {
	for _, tc := range []struct {
		name              string
		manual, inherited []string
		denied            string
		want              int
		wantErr           bool
	}{
		{name: "agent only", inherited: []string{"a", "b"}, want: 2},
		{name: "merged and deduplicated", manual: []string{"a", "c"}, inherited: []string{"a", "b", "b"}, want: 3},
		{name: "deduplicate before limit", manual: []string{"a", "a", "a", "a", "a", "a", "a", "a", "a"}, inherited: []string{"a"}, want: 1},
		{name: "no permission bypass", inherited: []string{"private"}, denied: "private", wantErr: true},
		{name: "combined limit", manual: []string{"1", "2", "3", "4"}, inherited: []string{"5", "6", "7", "8", "9"}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := map[string]int{}
			result, err := ResolveRequestContext(context.Background(), "hello", RequestSelection{AgentID: "agent", SkillIDs: tc.manual}, func(_ context.Context, kind, id string) (InstructionSnapshot, error) {
				if kind == "agent" {
					// Decode the trusted resolver snapshot so this regression fails on behavior,
					// even before the dependency field is implemented.
					data, _ := json.Marshal(map[string]any{"id": "agent", "content": "instruction", "skill_ids": tc.inherited})
					var snapshot InstructionSnapshot
					_ = json.Unmarshal(data, &snapshot)
					return snapshot, nil
				}
				calls[id]++
				if id == tc.denied {
					return InstructionSnapshot{}, errors.New("forbidden")
				}
				return InstructionSnapshot{ID: id, Package: &protocol.SkillRef{SkillID: id, Version: "3", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object-" + id}}, nil
			})
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v wantErr=%v skills=%+v", err, tc.wantErr, result.Skills)
			}
			if tc.wantErr {
				return
			}
			if len(result.Skills) != tc.want {
				t.Fatalf("got %d skills, want %d", len(result.Skills), tc.want)
			}
			for id, n := range calls {
				if n != 1 {
					t.Fatal(fmt.Sprintf("%s resolved %d times", id, n))
				}
			}
			if !strings.Contains(string(result.Agent), `"skill_ids"`) {
				t.Fatal("Agent dependency snapshot missing")
			}
		})
	}
}
