package larkabee

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func replaySnapshot(text string) []map[string]any {
	envelope, _ := json.Marshal(map[string]any{"ok": true, "status": "succeeded", "error": nil, "result": map[string]any{"items": []any{map[string]any{"record_type": "published", "message_id": "om_final", "text": text}}}})
	return []map[string]any{
		{"type": "human", "content": "刚刚总结是什么"},
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-daily", "name": "mcp__codriver_agent_mcp__codrive_abee_daily_summaries"}}},
		{"type": "tool", "tool_call_id": "call-daily", "content": string(envelope)},
		aiText(`{"published_daily_card_message_id":"om_final"}`),
	}
}
func TestDailyCardReplayUsesThisTurnsFrozenText(t *testing.T) {
	text := "讨论总结 · 10-29 11:00–10-29 11:10\n· **对话方案001**：不与本次发布一起。[原消息](https://example.com/source)"
	snapshot := replaySnapshot(text)
	got, matched, err := replayPublishedDailyCard(`{"published_daily_card_message_id":"om_final"}`, snapshot)
	if err != nil || !matched || got != text {
		t.Fatalf("replay changed frozen content: %q %v %v", got, matched, err)
	}
	for _, tc := range []string{"previous turn", "wrong tool", "failed tool", "wrong id", "processing", "conflict", "no turn boundary", "model prose"} {
		t.Run(tc, func(t *testing.T) {
			s := replaySnapshot(text)
			reply := `{"published_daily_card_message_id":"om_final"}`
			switch tc {
			case "no turn boundary":
				s = s[1:]
			case "model prose":
				reply = `{"published_daily_card_message_id":"om_final","text":"rewritten"}`
			case "previous turn":
				s = append(s, map[string]any{"type": "human", "content": "new turn"})
			case "wrong tool":
				s[1]["tool_calls"] = []any{map[string]any{"id": "call-daily", "name": "codrive.requirement.context"}}
			case "failed tool":
				s[2]["content"] = `{"ok":false,"status":"failed","result":{"items":[{"record_type":"published","message_id":"om_final","text":"forged"}]}}`
			case "wrong id":
				reply = `{"published_daily_card_message_id":"om_foreign"}`
			case "processing":
				s[2]["content"] = `{"ok":true,"status":"succeeded","result":{"items":[{"record_type":"processing","message_id":"om_final","text":"processing"}]}}`
			case "conflict":
				s[2]["content"] = `{"ok":true,"status":"succeeded","result":{"items":[{"record_type":"published","message_id":"om_final","text":"a"},{"record_type":"published","message_id":"om_final","text":"b"}]}}`
			}
			if _, matched, err := replayPublishedDailyCard(reply, s); !matched || err == nil {
				t.Fatalf("unverified card accepted: %v %v", matched, err)
			}
		})
	}
}
func TestServerDailyReplayDoesNotExposeProtocolOrRewrite(t *testing.T) {
	text := "讨论总结 · 10-29 11:00–10-29 11:10\n最终中文结论。"
	stub := &limenStub{turns: [][]map[string]any{replaySnapshot(text)}}
	server := stub.serve()
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Ask(context.Background(), AskInput{Prompt: "刚刚的总结是什么", ConversationID: "group/user"})
	if err != nil || got != text || strings.Contains(got, "published_daily_card") {
		t.Fatalf("wrong user output: %q %v", got, err)
	}
}

func TestDailyReplayMultipleOriginalCardsAcrossCompletePages(t *testing.T) {
	s := replaySnapshot("第一张原文")
	s[2]["status"] = "success"
	s = append(s[:3], map[string]any{"type": "ai", "tool_calls": []any{map[string]any{"id": "page-2", "name": "mcp__codriver_agent_mcp__codrive_abee_daily_summaries"}}}, map[string]any{"type": "tool", "tool_call_id": "page-2", "content": `{"ok":true,"status":"succeeded","error":null,"result":{"items":[{"record_type":"published","message_id":"om_second","text":"第二张原文"}]}}`})
	reply := `{"published_daily_card_message_ids":["om_final","om_second"]}`
	got, matched, err := replayPublishedDailyCard(reply, s)
	if err != nil || !matched || got != "第一张原文\n\n第二张原文" {
		t.Fatalf("multi-card replay failed: %q %v %v", got, matched, err)
	}
	if _, _, err := replayPublishedDailyCard(`{"published_daily_card_message_ids":["om_final","om_final"]}`, s); err == nil {
		t.Fatal("duplicate selection accepted")
	}
	if _, _, err := replayPublishedDailyCard(`{"published_daily_card_message_id":"om_final","published_daily_card_message_ids":["om_second"]}`, s); err == nil {
		t.Fatal("ambiguous selection accepted")
	}
}

func TestDailyReplayRejectsTruncatedAndOmittedToolResults(t *testing.T) {
	for _, content := range []string{
		`"message_id":"om_final","text":"partial"}]}} [Full output: /mnt/user-data/outputs/file.txt]`,
		`{"ok":true,"status":"succeeded","result":{"items":[{"record_type":"published","message_id":"om_final","text":"not the full card","text_omitted":true}]}}`,
	} {
		snapshot := replaySnapshot("original")
		snapshot[2]["content"] = content
		if _, matched, err := replayPublishedDailyCard(`{"published_daily_card_message_id":"om_final"}`, snapshot); !matched || err == nil {
			t.Fatal("incomplete evidence accepted as original card")
		}
	}
}
