package larkabee

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestTodoCompletionContextReflectsCurrentBackendCapabilityWithoutWrite(t *testing.T) {
	for _, mode := range []string{"configured", "not configured", "missing turn", "missing actor"} {
		t.Run(mode, func(t *testing.T) {
			stub := &limenStub{turns: [][]map[string]any{{aiText("read-only explanation")}}}
			server := stub.serve()
			defer server.Close()
			called := 0
			c, e := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee", DoneReactionConfigured: func(ctx context.Context) bool {
				called++
				if TurnContextFrom(ctx).ChatID != "oc_current" {
					t.Fatal("wrong context")
				}
				return mode == "configured"
			}}, server.Client())
			if e != nil {
				t.Fatal(e)
			}
			ctx := WithTurnContext(context.Background(), NewTurnContext("om_question", "oc_current"))
			if mode == "missing turn" {
				ctx = context.Background()
			}
			user := "current-user"
			if mode == "missing actor" {
				user = ""
			}
			_, e = c.Ask(ctx, AskInput{UserID: user, ConversationID: "group/user", Prompt: "只解释完成规则，不关闭任务"})
			if e != nil {
				t.Fatal(e)
			}
			if len(stub.prompts) != 1 {
				t.Fatal("model was rerun")
			}
			prompt := stub.prompts[0]
			parts := strings.Split(prompt, "<lark_task_completion_capabilities>")
			if mode == "missing turn" || mode == "missing actor" {
				if called != 0 || len(parts) != 1 {
					t.Fatal("unscoped capability exposed")
				}
				return
			}
			if len(parts) != 2 || called != 1 {
				t.Fatal("current capability missing")
			}
			var info struct {
				PlainText   bool `json:"plain_text_completes_task"`
				Manual      bool `json:"manual_task_completion_supported"`
				ReadOnly    bool `json:"todo_query_is_read_only"`
				Done        bool `json:"done_reaction_configured_for_current_group"`
				Eligibility bool `json:"task_eligibility_verified"`
			}
			if json.Unmarshal([]byte(strings.Split(parts[1], "</lark_task_completion_capabilities>")[0]), &info) != nil || info.PlainText || !info.Manual || !info.ReadOnly || info.Done != (mode == "configured") || info.Eligibility {
				t.Fatal("capability confused with task success or write authority")
			}
		})
	}
}
