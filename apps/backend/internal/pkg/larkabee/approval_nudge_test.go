package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// 用户已经回了「确认」，模型却没去调工具——库里没变化、审计没记录，用户还以为写好了。
// 2026-09-22 test 实测 bug 1/3、project 1/2。这里用假 limen 把两种走向都钉住：
// 催一次就补上了 / 催完仍然不做要如实告诉用户。

const nudgeToken = "cft_abc123"

// limenStub 按顺序回放每一轮的 messages 快照，并记录收到的 prompt。
type limenStub struct {
	mu      sync.Mutex
	turns   [][]map[string]any
	prompts []string
}

func (s *limenStub) serve() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			fmt.Fprint(w, `{"thread_id":"thread-1"}`)
			return
		}
		var body struct {
			Input struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			} `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		if len(body.Input.Messages) > 0 {
			s.prompts = append(s.prompts, body.Input.Messages[0].Content)
		}
		var snapshot []map[string]any
		if len(s.turns) > 0 {
			snapshot = s.turns[0]
			s.turns = s.turns[1:]
		}
		s.mu.Unlock()
		payload, _ := json.Marshal(map[string]any{"messages": snapshot})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: values\ndata: %s\n\n", payload)
	}))
}

func aiText(text string) map[string]any { return map[string]any{"type": "ai", "content": text} }

// aiToolCall 是模型带着 confirm_token 真的发起了调用。
func aiToolCall(token string) map[string]any {
	return map[string]any{"type": "ai", "content": "", "tool_calls": []any{
		map[string]any{"name": "codrive.bug.save", "args": map[string]any{"confirm_token": token}},
	}}
}

func askWithApproval(t *testing.T, turns [][]map[string]any) (string, []string) {
	t.Helper()
	stub := &limenStub{turns: turns}
	server := stub.serve()
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.Ask(context.Background(), AskInput{
		ConversationID: "chat/user", UserID: "u", Prompt: "[用户已确认执行] ...",
		Approvals: []ConfirmationTicket{{Tool: "codrive.bug.save", ConfirmToken: nudgeToken}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return reply, stub.prompts
}

func TestApprovalIsNudgedOnceWhenModelSkipsTheToolCall(t *testing.T) {
	reply, prompts := askWithApproval(t, [][]map[string]any{
		{{"type": "human", "content": "确认"}, aiText("当前没有待确认的操作。")}, // 第一轮：光说不做
		{{"type": "human", "content": "催"}, aiToolCall(nudgeToken), aiText("已完成。")},
	})
	if len(prompts) != 2 {
		t.Fatalf("应当催办一次，实际发起 %d 轮：%v", len(prompts), prompts)
	}
	if !strings.Contains(prompts[1], nudgeToken) || !strings.Contains(prompts[1], "codrive.bug.save") {
		t.Fatalf("催办话术要点名工具与票面，实际：%q", prompts[1])
	}
	if !strings.Contains(reply, "已完成") {
		t.Fatalf("催办成功后应当把补做的结果回给用户，实际：%q", reply)
	}
	if strings.Contains(reply, "仍然没有执行成功") {
		t.Fatalf("这笔其实做成了，不该报失败：%q", reply)
	}
}

func TestApprovalFailureIsToldPlainlyWhenNudgeAlsoFails(t *testing.T) {
	reply, prompts := askWithApproval(t, [][]map[string]any{
		{{"type": "human", "content": "确认"}, aiText("当前没有待确认的操作。")},
		{{"type": "human", "content": "催"}, aiText("好的。")}, // 催了还是不做
	})
	if len(prompts) != 2 {
		t.Fatalf("只应催一次，不做无限重试，实际 %d 轮", len(prompts))
	}
	if !strings.Contains(reply, "仍然没有执行成功") {
		t.Fatalf("催完仍未执行必须如实告知，实际：%q", reply)
	}
}

func TestApprovalThatWasExecutedIsNotNudged(t *testing.T) {
	_, prompts := askWithApproval(t, [][]map[string]any{
		{{"type": "human", "content": "确认"}, aiToolCall(nudgeToken), aiText("已完成。")},
	})
	if len(prompts) != 1 {
		t.Fatalf("模型已经照做了就不该再催，实际 %d 轮", len(prompts))
	}
}

func TestOrdinaryTurnWithoutApprovalIsNeverNudged(t *testing.T) {
	stub := &limenStub{turns: [][]map[string]any{
		{{"type": "human", "content": "q"}, aiText("REQ-3546 在质量审查阶段。")},
	}}
	server := stub.serve()
	defer server.Close()
	client, _ := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if _, err := client.Ask(context.Background(), AskInput{ConversationID: "chat/user", UserID: "u", Prompt: "q"}); err != nil {
		t.Fatal(err)
	}
	if len(stub.prompts) != 1 {
		t.Fatalf("普通问答不得触发催办，实际 %d 轮", len(stub.prompts))
	}
}
