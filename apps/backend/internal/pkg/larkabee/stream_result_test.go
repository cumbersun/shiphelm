package larkabee

import (
	"strings"
	"testing"
)

func TestLarkStreamNeverReturnsPreviousTurnOrToolCallAsFinalAnswer(t *testing.T) {
	for _, tt := range []struct {
		name, frames, want string
		wantErr            bool
	}{
		{"current answer", `{"messages":[{"type":"ai","content":"old"},{"type":"human","content":"new"},{"type":"ai","content":"new answer"}]}`, "new answer", false},
		{"old answer only", `{"messages":[{"type":"ai","content":"old"},{"type":"human","content":"new"}]}`, "", false},
		{"tool running", `{"messages":[{"type":"ai","content":"old"},{"type":"ai","content":"checking","tool_calls":[{"name":"platform.list"}]}]}`, "", false},
		{"tool result", `{"messages":[{"type":"ai","content":"checking"},{"type":"tool","content":"private tool result"}]}`, "", false},
		{"xml call", `{"messages":[{"type":"ai","content":"<tool_calls><knowledge_search>query</knowledge_search></tool_calls>"}]}`, "", false},
		{"done marker", "{\"messages\":[{\"type\":\"ai\",\"content\":\"answer\"}]}\n\ndata: [DONE]", "answer", false},
		{"error after answer", "{\"messages\":[{\"type\":\"ai\",\"content\":\"partial\"}]}\n\nevent: error\ndata: {\"message\":\"private error\"}", "", true},
		{"later turn clears earlier value", "{\"messages\":[{\"type\":\"ai\",\"content\":\"old\"}]}\n\nevent: values\ndata: {\"messages\":[{\"type\":\"human\",\"content\":\"new\"}]}", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reply, err := readLatestAssistantText(strings.NewReader("event: values\ndata: " + tt.frames + "\n\n"))
			if (err != nil) != tt.wantErr || reply != tt.want || (err != nil && strings.Contains(err.Error(), "private error")) {
				t.Fatalf("reply=%q err=%v", reply, err)
			}
		})
	}
}
