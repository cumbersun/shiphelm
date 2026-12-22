package logic

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestDailyWikiDocumentRequiresResolvedTargetAndFullRead(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	m := larkopenapi.ChatMessage{MessageID: "om_wiki", ChatID: "oc_1", CreateTime: "1790553600000"}
	m.Body.Content = `{"text":"方案 https://example.larksuite.com/wiki/wiki123@_user_1"}`
	m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","name":"读者"}`)}
	in := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{m}}
	wiki := []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "wiki-call", "name": "mcp__codriver_agent_mcp__codrive_lark_wiki_node", "args": map[string]any{"token": "wiki123"}}}},
		{"type": "tool", "tool_call_id": "wiki-call", "structuredContent": map[string]any{"ok": true, "status": "succeeded", "error": nil, "result": map[string]any{"node": map[string]any{"obj_type": "docx", "obj_token": "doc123"}}}},
	}
	partial := successfulDocumentReadSnapshot("doc123")
	partial[1]["structuredContent"] = map[string]any{"ok": true, "status": "succeeded", "error": nil, "result": map[string]any{"has_more": true, "page_token": "next"}}
	deniedWiki := []map[string]any{wiki[0], {"type": "tool", "tool_call_id": "wiki-call", "structuredContent": map[string]any{"ok": false, "status": "failed", "error": map[string]any{"code": "PERMISSION_DENIED"}}}}
	for _, tc := range []struct {
		name     string
		snapshot []map[string]any
		want     string
	}{
		{"resolved and fully read", append(append([]map[string]any{}, wiki...), successfulDocumentReadSnapshot("doc123")...), "no_change"},
		{"resolve alone is not content", wiki, "incomplete"},
		{"unrelated document does not count", append(append([]map[string]any{}, wiki...), successfulDocumentReadSnapshot("other-doc")...), "incomplete"},
		{"direct target read without resolution is insufficient", successfulDocumentReadSnapshot("doc123"), "incomplete"},
		{"partial target read is insufficient", append(append([]map[string]any{}, wiki...), partial...), "incomplete"},
		{"permission denied cannot establish target", append(append([]map[string]any{}, deniedWiki...), successfulDocumentReadSnapshot("doc123")...), "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &dailySummaryAskerFake{reply: dailySkipReply, snapshot: tc.snapshot}
			got, err := GenerateAbeeDailySummary(context.Background(), fake, in)
			if err != nil || got.Outcome != tc.want {
				t.Fatalf("outcome=%s want=%s err=%v", got.Outcome, tc.want, err)
			}
		})
	}
}
