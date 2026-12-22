package larkabee

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// 出站必须把本轮锚点同时放进 X-Request-Id 与 X-Gate-Trace-Id。
//
// X-Gate-Trace-Id 这一条是与 limen 对齐的关键：limen 的 TraceHeaderNormalizationMiddleware
// 优先采纳它作为自己的 trace_id（缺失才回退 traceparent，再缺才自己 uuid4），
// 所以这个值会原样出现在 limen 的 agent_action 日志里。少了它，两边日志又对不上了。
func TestNewRequestCarriesTurnAnchorAsRequestAndTraceHeaders(t *testing.T) {
	client, err := NewServerClient(ServerClientConfig{BaseURL: "http://limen.test", AssistantID: "a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	turn := TurnContext{TurnID: "turn-abc", MessageID: "om_m1", ChatID: "oc_c1"}
	ctx := WithTurnContext(context.Background(), turn)

	req, err := client.newRequest(ctx, http.MethodPost, "/threads", nil, "user-1", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("X-Request-Id"); got != turn.TurnID {
		t.Errorf("X-Request-Id = %q, want %q", got, turn.TurnID)
	}
	if got := req.Header.Get("X-Gate-Trace-Id"); got != turn.TurnID {
		t.Errorf("X-Gate-Trace-Id = %q, want %q（limen 靠它采纳我方 trace_id）", got, turn.TurnID)
	}
	if got := req.Header.Get("traceparent"); got != "" {
		t.Errorf("traceparent = %q，TurnID 不是 32 位 hex 时不能发，否则和 X-Gate-Trace-Id 不是同一串", got)
	}
	if got := req.Header.Get("X-Limen-Codrive-Message-Id"); got != turn.MessageID {
		t.Errorf("X-Limen-Codrive-Message-Id = %q, want %q", got, turn.MessageID)
	}
	if got := req.Header.Get("X-Gate-Codrive-Chat-Id"); got != turn.ChatID {
		t.Errorf("X-Gate-Codrive-Chat-Id = %q, want %q", got, turn.ChatID)
	}
}

// traceparent 不在组请求时写。Span id 要等客户端 Span 建出来才有。
func TestNewRequestLeavesTraceparentToTheClientSpan(t *testing.T) {
	client, err := NewServerClient(ServerClientConfig{BaseURL: "http://limen.test", AssistantID: "a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const traceID = "0123456789abcdef0123456789abcdef"
	ctx := WithTurnContext(context.Background(), TurnContext{TurnID: traceID, MessageID: "om_m1", ChatID: "oc_c1"})
	req, err := client.newRequest(ctx, http.MethodPost, "/threads", nil, "user-1", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("X-Gate-Trace-Id"); got != traceID {
		t.Fatalf("X-Gate-Trace-Id = %q, want %q", got, traceID)
	}
	if got := req.Header.Get("traceparent"); got != "" {
		t.Fatalf("traceparent = %q，应留到出站 Span 再写", got)
	}
}

// 没有锚点时（本地联调、单测直调 client）必须现场生成 32 位 hex。
// 带横杠的 UUID 会被 limen 剥掉再进 Langfuse，日志和那边对不上，traceparent 也发不出去。
func TestNewRequestFallsBackToGeneratedIDWithoutTurnContext(t *testing.T) {
	client, err := NewServerClient(ServerClientConfig{BaseURL: "http://limen.test", AssistantID: "a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	req, err := client.newRequest(context.Background(), http.MethodPost, "/threads", nil, "user-1", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	requestID := req.Header.Get("X-Request-Id")
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(requestID) {
		t.Fatalf("X-Request-Id = %q，want 32 位小写 hex", requestID)
	}
	if got := req.Header.Get("X-Gate-Trace-Id"); got != requestID {
		t.Errorf("X-Gate-Trace-Id = %q, want 与 X-Request-Id 同值 %q", got, requestID)
	}
	if got := req.Header.Get("traceparent"); got != "" {
		t.Errorf("traceparent = %q，应留到出站 Span 再写", got)
	}
	if got := req.Header.Get("X-Limen-Codrive-Message-Id"); got != "" {
		t.Errorf("没有当前消息时不应生成 Lark 消息身份头，得到 %q", got)
	}
}

// 失败兜底那条日志必须带齐四个坐标，否则"从群里那条消息出发查这一轮"仍然走不通。
// 这正是 2026-09-24 生产两次失败查不动的直接原因：错误行只有 message_id。
func TestLogTurnEventCarriesAllCorrelationKeys(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	ctx := WithTurnContext(context.Background(), TurnContext{
		TurnID: "turn-abc", MessageID: "om_m1", ChatID: "oc_c1",
	})
	logTurnEvent(ctx, "lark_abee_query_failed", map[string]any{"error": "abee returned no assistant text"})

	var got map[string]any
	line := strings.TrimSpace(output.String())
	if idx := strings.Index(line, "{"); idx >= 0 {
		line = line[idx:] // 去掉 log 包的时间戳前缀
	}
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("日志不是合法 JSON: %v (%s)", err, output.String())
	}
	for key, want := range map[string]string{
		"event":      "lark_abee_query_failed",
		"request_id": "turn-abc",
		"trace_id":   "turn-abc",
		"message_id": "om_m1",
		"chat_id":    "oc_c1",
		"error":      "dependency_failed",
	} {
		if got[key] != want {
			t.Errorf("%s = %v, want %q", key, got[key], want)
		}
	}
}

// 同一轮里，流诊断行与失败兜底行必须共享同一个 request_id——
// 这是"两族日志能拼起来"的全部意义所在。
func TestDiagnosticsAndFailureLogShareTheSameAnchor(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	turn := TurnContext{TurnID: "turn-shared", MessageID: "om_m1", ChatID: "oc_c1"}
	ctx := WithTurnContext(context.Background(), turn)

	newStreamDiagnostics(turn.TurnID, "thread-1", turn).finish(nil)
	logTurnEvent(ctx, "lark_abee_query_failed", map[string]any{"error": "boom"})

	// 按意图断言而不是数条数：诊断本身会打 request_started 与 completed 两行，
	// 条数会随 emit 时机变，但"每一行都带同一个锚点"才是这个机制的要求。
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		if idx := strings.Index(line, "{"); idx >= 0 {
			lines = append(lines, line[idx:])
		}
	}
	if len(lines) < 2 {
		t.Fatalf("应至少有诊断行与失败行两类日志，实际：%s", output.String())
	}
	sawStream, sawFailure := false, false
	for _, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("日志不是合法 JSON: %v (%s)", err, line)
		}
		if entry["request_id"] != turn.TurnID {
			t.Errorf("这一行没带本轮锚点：%s", line)
		}
		if entry["message_id"] != turn.MessageID {
			t.Errorf("这一行没带 Lark 坐标：%s", line)
		}
		switch entry["event"] {
		case "lark_abee_stream":
			sawStream = true
		case "lark_abee_query_failed":
			sawFailure = true
		}
	}
	if !sawStream || !sawFailure {
		t.Fatalf("两族日志都要出现（stream=%v failure=%v）：%s", sawStream, sawFailure, output.String())
	}
}

// TurnID 必须是 32 位小写 hex，**不能带横杠**。
//
// 这不是格式洁癖，是为了让排查的人**只记一个值**。
// limen 上报 Langfuse 时会把 trace id 规范化成 32 位 hex（W3C traceparent 的
// 格式要求）。如果我方发 UUID，它会把横杠去掉，同一轮对话就在两边留下
// 同一个值的两种写法：
//
//	我方日志   70230cb5-93e4-4142-b39b-dfa78e0184b8
//	Langfuse   70230cb593e44142b39bdfa78e0184b8
//
// 于是查的人必须先手动去横杠才能拼出 Langfuse 的 URL——纯摩擦，而且
// 32 位 hex 抄错一个字符就是 Trace not found（2026-09-28 实际发生过）。
// 生成 hex 之后两边字面量完全相同，复制粘贴即可，连文档都不需要。
func TestTurnIDIsBareHexSoBothSidesShareOneLiteral(t *testing.T) {
	const hex32 = `^[0-9a-f]{32}$`
	seen := make(map[string]struct{}, 200)
	for i := 0; i < 200; i++ {
		id := NewTurnContext("om_x", "oc_y").TurnID
		if matched, _ := regexp.MatchString(hex32, id); !matched {
			t.Fatalf("TurnID = %q，必须是 32 位小写 hex；带横杠会让 Langfuse 那边变成另一种写法", id)
		}
		if strings.Contains(id, "-") {
			t.Fatalf("TurnID = %q 含横杠——这正是要消除的那个差异", id)
		}
		seen[id] = struct{}{}
	}
	// 顺带守住随机性：200 次不该有碰撞。
	if len(seen) != 200 {
		t.Fatalf("200 次生成只得到 %d 个不同的 TurnID，随机性有问题", len(seen))
	}
}

// 拿我方日志里的 trace_id，必须能**原样**拼成 Langfuse 的 trace URL。
// 这条用例就是「不需要文档」的可执行版本：不做任何转换。
func TestTurnIDGoesStraightIntoLangfuseURL(t *testing.T) {
	id := NewTurnContext("om_x", "oc_y").TurnID
	url := "https://langfuse.example/project/p1/traces/" + id // 注意：没有任何 Replace
	if strings.Contains(url, "-") {
		t.Fatalf("URL = %q 里出现横杠，说明还要手动转换一次", url)
	}
	// limen 侧的规范化规则：去横杠转小写后必须是 32 位 hex。
	// 我方已经是 hex，所以规范化是恒等变换 —— 两边字面量相同。
	normalized := strings.ToLower(strings.ReplaceAll(id, "-", ""))
	if normalized != id {
		t.Fatalf("limen 规范化后 %q != 我方 %q，两边又会出现两种写法", normalized, id)
	}
}
