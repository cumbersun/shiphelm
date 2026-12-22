package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type dailyDeliveryAskerFunc func(context.Context, larkabee.AskInput) (string, []map[string]any, error)

func (f dailyDeliveryAskerFunc) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	return f(ctx, input)
}

func TestAbeeDailyDeliveryAcceptsToolOnlyRunButRejectsRunFailure(t *testing.T) {
	start := time.Date(2026, 10, 11, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-11", WindowStart: start, WindowEnd: start.Add(time.Hour)}
	snapshot := []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "submit", "name": abeeDailySubmitToolName, "args": map[string]any{"decision": "publish", "markdown": "**回归通过**：明日发布。"}}}},
		{"type": "tool", "tool_call_id": "submit", "content": `{"ok":true,"status":"succeeded","result":{"accepted":true},"error":null}`},
	}
	for _, tc := range []struct {
		name        string
		err         error
		wantPublish bool
	}{
		{"tool-only completed run", larkabee.ErrEmptyAbeeReply, true},
		{"interrupted run", errors.New("stream interrupted"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asker := dailyDeliveryAskerFunc(func(context.Context, larkabee.AskInput) (string, []map[string]any, error) {
				return "", snapshot, tc.err
			})
			result, err := GenerateAbeeDailySummary(context.Background(), asker, input)
			if (err == nil && result.Outcome == "changes") != tc.wantPublish {
				t.Fatalf("result=%+v err=%v wantPublish=%v", result, err, tc.wantPublish)
			}
		})
	}
}

func TestAbeeDailyDeliveryFromToolSnapshot(t *testing.T) {
	call := func(id, decision, markdown string) map[string]any {
		return map[string]any{"type": "ai", "tool_calls": []any{map[string]any{
			"id": id, "name": "mcp__codriver_agent_mcp__codrive_abee_daily_submit",
			"args": map[string]any{"decision": decision, "markdown": markdown},
		}}}
	}
	ack := func(id string, ok bool) map[string]any {
		return map[string]any{"type": "tool", "tool_call_id": id, "content": map[bool]string{true: `{"ok":true,"status":"succeeded","result":{"accepted":true},"error":null}`, false: `{"ok":false,"status":"failed","result":null,"error":{"code":"BAD_INPUT"}}`}[ok]}
	}
	for _, tc := range []struct {
		name     string
		messages []map[string]any
		want     string
		bad      bool
	}{
		{"publish", []map[string]any{call("a", "publish", "**进展**\n[需求](https://example.test/?a=1&b=2) 😄"), ack("a", true)}, "publish", false},
		{"skip", []map[string]any{call("a", "skip", ""), ack("a", true)}, "skip", false},
		{"accepted extra tool argument", []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "a", "name": abeeDailySubmitToolName, "args": map[string]any{"decision": "publish", "markdown": "**回归待完成**：QA 明日复测。", "description": "已核对上下文"}}}}, ack("a", true)}, "publish", false},
		{"missing ack", []map[string]any{call("a", "publish", "x")}, "", true},
		{"failed tool", []map[string]any{call("a", "publish", "x"), ack("a", false)}, "", true},
		{"structured receipt", []map[string]any{call("a", "skip", ""), {"type": "tool", "tool_call_id": "a", "structuredContent": map[string]any{"ok": true, "status": "succeeded", "result": map[string]any{"accepted": true}, "error": nil}}}, "skip", false},
		{"MCP text block receipt", []map[string]any{call("a", "skip", ""), {"type": "tool", "tool_call_id": "a", "content": []any{map[string]any{"type": "text", "text": `{"ok":true,"status":"succeeded","result":{"accepted":true},"error":null}`}}}}, "skip", false},
		{"prose only", []map[string]any{{"type": "ai", "content": `{"decision":"publish","markdown":"x"}`}}, "", true},
		{"wrong call id", []map[string]any{call("a", "publish", "x"), ack("b", true)}, "", true},
		{"conflicting submissions", []map[string]any{call("a", "publish", "x"), ack("a", true), call("b", "skip", ""), ack("b", true)}, "", true},
		{"duplicate submissions", []map[string]any{call("a", "skip", ""), ack("a", true), call("b", "skip", ""), ack("b", true)}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := abeeDailyDeliveryFromSnapshot(tc.messages)
			if (err != nil) != tc.bad {
				t.Fatalf("error=%v wantBad=%v raw=%q", err, tc.bad, raw)
			}
			if !tc.bad {
				result, err := parseAbeeDailyMarkdown(raw, AbeeDailySummaryInput{}, nil)
				if err != nil || (tc.want == "skip" && result.Outcome != "no_change") || (tc.want == "publish" && result.Outcome != "changes") {
					t.Fatalf("invalid result: %+v, %v", result, err)
				}
			}
		})
	}
}
