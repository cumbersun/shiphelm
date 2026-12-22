package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestAgentMCPPreauthorizationWireValidation(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"legacy", "", true},
		{"default", `,"confirmation_mode":"required"`, true},
		{"authorized", `,"confirmation_mode":"preauthorized","authorization_note":"用户授权该需求摘要自动更新"`, true},
		{"missing note", `,"confirmation_mode":"preauthorized"`, false},
		{"blank note", `,"confirmation_mode":"preauthorized","authorization_note":" "`, false},
		{"unknown mode", `,"confirmation_mode":"disabled"`, false},
		{"note without mode", `,"authorization_note":"user consent"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ctx types.AgentMCPContext
			decoder := json.NewDecoder(strings.NewReader(`{"source_app":"agent-mcp","request_id":"fixture","action_id":"fixture"` + tc.fields + `}`))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&ctx); err != nil {
				t.Fatal(err)
			}
			if err := validateAgentMCPContext(ctx, true); (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}
