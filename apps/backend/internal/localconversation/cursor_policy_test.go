package localconversation

import (
	"encoding/json"
	"testing"
)

func TestCursorBetaRequestPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, agent, meta string
		bad               bool
	}{
		{"plain", `{"execution_permission_mode":"ask"}`, `{}`, false},
		{"auto", `{"execution_permission_mode":"auto"}`, `{}`, false},
		{"full", `{"execution_permission_mode":"full"}`, `{}`, false},
		{"material", `{}`, `{"selection":{"material_ids":["m"]}}`, false},
		{"skill", `{}`, `{"selection":{"skill_ids":["s"]}}`, false},
		{"agent", `{"id":"agent"}`, `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := CreateMessageRunInput{RequestContext: PreparedRequestContext{Agent: json.RawMessage(tc.agent), Meta: json.RawMessage(tc.meta)}}
			if err := checkCursorRequest("cursor", in); (err != nil) != tc.bad {
				t.Fatalf("err=%v", err)
			}
			if err := checkCursorRequest("codex", in); err != nil {
				t.Fatal(err)
			}
		})
	}
}
