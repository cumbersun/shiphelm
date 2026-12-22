package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func msgs(raw string) []map[string]any {
	var out []map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		panic(err)
	}
	return out
}

// 2026-09-18 群里实测抓到的形状：模型调 ask_user_input，工具回一句「卡已发出」，run 就结束，
// 没有任何 assistant 正文。网页靠前端渲染澄清卡，Lark 只能投影成文本。
const clarificationMessages = `[{"type":"human","content":"帮我建个需求"},{"type":"ai","tool_calls":[{"id":"call_1","name":"ask_user_input","args":{"questions":[{"question":"建在哪个空间？","type":"text_input"}]}}]},{"type":"tool","name":"ask_user_input","tool_call_id":"call_1","content":"Clarification card sent. Wait for user reply before continuing."}]`

func TestDetectPendingClarificationAndRender(t *testing.T) {
	pending := detectPendingInterrupt(msgs(clarificationMessages))
	if pending == nil || pending.Kind != PendingClarification || len(pending.Questions) != 1 {
		t.Fatalf("pending = %+v", pending)
	}
	rendered := renderPending(pending)
	if !strings.Contains(rendered, "建在哪个空间？") || !strings.Contains(rendered, "直接 @ 我回复") {
		t.Fatalf("rendered = %q", rendered)
	}
	// 用户回复后这条澄清就闭合了，不能再当作待处理。
	closed := append(msgs(clarificationMessages), map[string]any{"type": "human", "content": "默认空间"})
	if got := detectPendingInterrupt(closed); got != nil {
		t.Fatalf("closed clarification still pending: %+v", got)
	}
}

func TestClarificationContinuationFormatsQA(t *testing.T) {
	pending := detectPendingInterrupt(msgs(clarificationMessages))
	if got := continuationFor(pending, "默认空间"); got != "Q: 建在哪个空间？\nA: 默认空间" {
		t.Fatalf("continuation = %q", got)
	}
	if got := continuationFor(pending, "取消"); got != userDismissMessage {
		t.Fatalf("dismiss = %q", got)
	}
	multi := &PendingInterrupt{Kind: PendingClarification, Questions: []ClarificationQuestion{{Question: "空间?"}, {Question: "优先级?"}}}
	if got := continuationFor(multi, "默认空间\nP1"); got != "Q: 空间?\nA: 默认空间\n\nQ: 优先级?\nA: P1" {
		t.Fatalf("multi = %q", got)
	}
	// 少答的题按 [No preference]，与网页一致。
	if got := continuationFor(multi, "默认空间"); !strings.Contains(got, "A: [No preference]") {
		t.Fatalf("missing answer = %q", got)
	}
}

// limen 现网形态：MCP_TOOL_ERROR 外壳里再包一层序列化过的 JSON（见 limenInterrupt.ts 注释）。
func confirmMessages(t *testing.T) []map[string]any {
	t.Helper()
	inner, err := json.Marshal(map[string]any{
		"ok": false, "status": "failed", "result": nil,
		"error": map[string]any{
			"code":    "CONFIRM_REQUIRED",
			"message": "这个写操作需要用户确认后才会执行。",
			"details": map[string]any{
				"confirm_token": "tok-123",
				"tool":          "codrive_requirement_save",
				"expires_at":    "2026-09-18T14:00:00Z",
				"summary": map[string]any{
					"action": "创建需求",
					"fields": []map[string]string{{"label": "标题", "value": "Lark 渠道联调验证"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := json.Marshal(map[string]any{"success": false, "code": "MCP_TOOL_ERROR", "message": string(inner)})
	if err != nil {
		t.Fatal(err)
	}
	return []map[string]any{
		{"type": "human", "content": "建需求"},
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "c1", "name": "codrive_requirement_save"}}},
		{"type": "tool", "name": "codrive_requirement_save", "tool_call_id": "c1", "content": string(outer)},
	}
}

func TestDetectPendingConfirmationThroughMcpErrorWrapper(t *testing.T) {
	pending := detectPendingInterrupt(confirmMessages(t))
	if pending == nil || pending.Kind != PendingConfirmation {
		t.Fatalf("pending = %+v", pending)
	}
	if len(pending.Confirmations) != 1 || pending.Confirmations[0].ConfirmToken != "tok-123" || pending.Confirmations[0].Tool != "codrive_requirement_save" {
		t.Fatalf("pending = %+v", pending)
	}
	rendered := renderPending(pending)
	if !strings.Contains(rendered, "创建需求") || !strings.Contains(rendered, "标题：Lark 渠道联调验证") || !strings.Contains(rendered, "回复「确认」") {
		t.Fatalf("rendered = %q", rendered)
	}
	approval := continuationFor(pending, "确认")
	if !strings.Contains(approval, "tok-123") || !strings.Contains(approval, "codrive_requirement_save") {
		t.Fatalf("approval = %q", approval)
	}
	if got := continuationFor(pending, "取消"); got != userDismissMessage {
		t.Fatalf("cancel = %q", got)
	}
	// 用户说了别的（不是确认也不是取消）→ 按普通消息走，绝不替用户点确认。
	if got := continuationFor(pending, "把标题改成别的"); got != "" {
		t.Fatalf("unrelated reply must not approve: %q", got)
	}
}

// 2026-09-18 群里实测：用户一句「ok，一起确认了」批准一批写操作，模型在同一轮里就把
// 确认票用掉了。若仍当作待确认，用户下一句「确认」会被翻译成再批准一次，诱导重复执行。
func TestDetectPendingSkipsAlreadyConsumedConfirmToken(t *testing.T) {
	messages := confirmMessages(t)
	if detectPendingInterrupt(messages) == nil {
		t.Fatal("baseline: confirmation should be pending before it is used")
	}
	used := append(messages,
		map[string]any{"type": "ai", "tool_calls": []any{map[string]any{
			"id": "c2", "name": "codrive_requirement_save",
			"args": map[string]any{"confirm_token": "tok-123", "title": "Lark 渠道联调验证"},
		}}},
		map[string]any{"type": "tool", "name": "codrive_requirement_save", "tool_call_id": "c2", "content": `{"ok":true,"status":"succeeded"}`},
	)
	if got := detectPendingInterrupt(used); got != nil {
		t.Fatalf("consumed confirmation still reported as pending: %+v", got)
	}
	// 用的是另一张票时，原来那张仍然待确认。
	other := append(messages,
		map[string]any{"type": "ai", "tool_calls": []any{map[string]any{
			"id": "c3", "name": "codrive_work_item_save",
			"args": map[string]any{"confirm_token": "tok-999"},
		}}},
	)
	if got := detectPendingInterrupt(other); got == nil || len(got.Confirmations) != 1 || got.Confirmations[0].ConfirmToken != "tok-123" {
		t.Fatalf("unrelated token must not clear the pending confirmation: %+v", got)
	}
}

func TestDetectPendingIgnoresMalformedAndPlainResults(t *testing.T) {
	for _, raw := range []string{
		`[{"type":"tool","name":"x","content":"not json"}]`,
		`[{"type":"tool","name":"x","content":"{\"error\":{\"code\":\"CONFIRM_REQUIRED\"}}"}]`,
		`[{"type":"tool","name":"x","content":"{\"ok\":true,\"result\":{}}"}]`,
		`[{"type":"ai","content":"just text"}]`,
	} {
		if got := detectPendingInterrupt(msgs(raw)); got != nil {
			t.Fatalf("malformed %s yielded %+v", raw, got)
		}
	}
}

// 端到端：run 停在澄清卡上 → 用户收到问题文本；下一轮回复被翻译成 Q/A 发回同一 thread。
func TestServerClientProjectsClarificationAndContinues(t *testing.T) {
	var prompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/limen/api/v1/threads" {
			writeJSON(t, w, map[string]any{"thread_id": "t1"})
			return
		}
		var body map[string]any
		decodeJSON(t, r, &body)
		in, _ := body["input"].(map[string]any)
		list, _ := in["messages"].([]any)
		first, _ := list[0].(map[string]any)
		prompt, _ := first["content"].(string)
		prompts = append(prompts, prompt)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(prompts) == 1 {
			// 第一轮：停在澄清卡，没有 assistant 正文。
			fmt.Fprintf(w, "event: values\ndata: {\"messages\":%s}\n\n", clarificationMessages)
		} else {
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"已创建\"}]}\n\n")
		}
	}))
	defer server.Close()

	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(client, ServiceConfig{})
	reply, err := service.ReplyFor(context.Background(), Message{ConversationID: "chat\x00user", Content: "帮我建个需求", UserID: "u1"})
	if err != nil {
		t.Fatalf("first turn error = %v", err)
	}
	if !strings.Contains(reply, "建在哪个空间？") {
		t.Fatalf("clarification not projected to the user: %q", reply)
	}
	if client.PendingInterruptFor(context.Background(), "chat\x00user", "u1") == nil {
		t.Fatal("pending clarification was not remembered")
	}

	reply, err = service.ReplyFor(context.Background(), Message{ConversationID: "chat\x00user", Content: "默认空间", UserID: "u1"})
	if err != nil || reply != "已创建" {
		t.Fatalf("second turn = %q, %v", reply, err)
	}
	if !strings.Contains(prompts[1], "Q: 建在哪个空间？\nA: 默认空间") {
		t.Fatalf("answer not sent as Q/A: %q", prompts[1])
	}
	if client.PendingInterruptFor(context.Background(), "chat\x00user", "u1") != nil {
		t.Fatal("pending state must clear once answered")
	}
}

// 2026-09-18 群里实测：一句话改派两个子任务 → 两笔写操作各拿一张确认票。
// 只回传一张会让另一笔悄悄丢掉，用户以为两笔都做了。
func TestPendingCollectsEveryUnconsumedTicketInTheTurn(t *testing.T) {
	ticket := func(token, tool string) map[string]any {
		inner, _ := json.Marshal(map[string]any{"ok": false, "error": map[string]any{
			"code": "CONFIRM_REQUIRED",
			"details": map[string]any{"confirm_token": token, "tool": tool,
				"summary": map[string]any{"action": "改派 " + tool}},
		}})
		outer, _ := json.Marshal(map[string]any{"code": "MCP_TOOL_ERROR", "message": string(inner)})
		return map[string]any{"type": "tool", "name": tool, "tool_call_id": token, "content": string(outer)}
	}
	messages := []map[string]any{
		{"type": "human", "content": "两个子任务都改派给他"},
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "a", "name": "codrive_work_item_save"}}},
		ticket("tok-A", "codrive_work_item_save"),
		ticket("tok-B", "codrive_work_item_save"),
	}
	pending := detectPendingInterrupt(messages)
	if pending == nil || len(pending.Confirmations) != 2 {
		t.Fatalf("pending = %+v, want 2 tickets", pending)
	}
	// 顺序按模型发起时的先后，不是倒着的。
	if pending.Confirmations[0].ConfirmToken != "tok-A" || pending.Confirmations[1].ConfirmToken != "tok-B" {
		t.Fatalf("ticket order = %+v", pending.Confirmations)
	}
	approval := continuationFor(pending, "确认")
	if !strings.Contains(approval, "tok-A") || !strings.Contains(approval, "tok-B") || !strings.Contains(approval, "一笔都不要漏") {
		t.Fatalf("approval must carry every token: %q", approval)
	}
	if rendered := renderPending(pending); !strings.Contains(rendered, "1) ") || !strings.Contains(rendered, "2) ") {
		t.Fatalf("rendered = %q", rendered)
	}
	// 其中一张已经用掉时，只剩另一张待确认。
	used := append(messages, map[string]any{"type": "ai", "tool_calls": []any{
		map[string]any{"id": "b", "name": "codrive_work_item_save", "args": map[string]any{"confirm_token": "tok-A"}},
	}})
	got := detectPendingInterrupt(used)
	if got == nil || len(got.Confirmations) != 1 || got.Confirmations[0].ConfirmToken != "tok-B" {
		t.Fatalf("after consuming tok-A: %+v", got)
	}
}
