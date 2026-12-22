package larkabee

import (
	"context"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type deadlineAfterDoneReader struct{}

func (deadlineAfterDoneReader) Read([]byte) (int, error) {
	return 0, context.DeadlineExceeded
}

func TestAssistantStreamDoneDoesNotWaitForTransportEOF(t *testing.T) {
	frames := sse("values", `{"messages":[{"id":"a","type":"ai","content":"answer"}]}`) + sse("", "[DONE]")
	reply, err := readAssistantStream(io.MultiReader(strings.NewReader(frames), deadlineAfterDoneReader{}), nil)
	if err != nil || reply != "answer" {
		t.Fatalf("read past run completion: reply=%q err=%v", reply, err)
	}
}

func TestAssistantStreamObservesEventKindsWithoutPayload(t *testing.T) {
	var events []string
	input := sse("metadata", `{"run_id":"r"}`) + sse("messages", `[{"id":"a","type":"ai","content":"answer"},{}]`) + sse("", "[DONE]")
	reply, err := readAssistantStreamEvents(strings.NewReader(input), nil, func(event string) { events = append(events, event) })
	if err != nil || reply != "answer" || !reflect.DeepEqual(events, []string{"metadata", "messages", "done"}) {
		t.Fatalf("reply=%q events=%v err=%v", reply, events, err)
	}
}

func TestAssistantStreamSubgraphDoneDoesNotFinishParentRun(t *testing.T) {
	input := sse("values", `{"messages":[{"id":"a","type":"ai","content":"intermediate"}]}`) +
		sse("messages|child", "[DONE]") +
		sse("values", `{"messages":[{"id":"b","type":"ai","content":"final"}]}`) + sse("", "[DONE]")
	reply, err := readAssistantStream(strings.NewReader(input), nil)
	if err != nil || reply != "final" {
		t.Fatalf("child ended parent: reply=%q err=%v", reply, err)
	}
}

func sse(event, data string) string { return "event: " + event + "\ndata: " + data + "\n\n" }

func TestAssistantStreamCombinesTuplesAndAuthoritativeSnapshots(t *testing.T) {
	input := sse("values", `{"messages":[{"id":"old","type":"ai","content":"previous"},{"type":"human","content":"query"}]}`) +
		sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"你"},{}]`) +
		sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"好"},{}]`) +
		sse("values", `{"messages":[{"id":"a","type":"ai","content":"你好！"}]}`)
	var updates []string
	reply, err := readAssistantStream(strings.NewReader(input), func(text string) { updates = append(updates, text) })
	if err != nil || reply != "你好！" || !reflect.DeepEqual(updates, []string{"你", "你好", "你好！"}) {
		t.Fatalf("reply=%q updates=%q err=%v", reply, updates, err)
	}
}

func TestAssistantStreamBoundsCurrentAnswerNotAgentHistory(t *testing.T) {
	// Agent loop 中会有多轮内部 assistant 状态；历史状态累计超过答案上限，
	// 不应阻止最后一条短的用户可见答复返回。
	var input strings.Builder
	for i := 0; i < 3; i++ {
		input.WriteString(sse("messages", `[{"id":"step-`+string(rune('a'+i))+`","type":"AIMessageChunk","content":"`+strings.Repeat("x", 800<<10)+`"},{}]`))
	}
	input.WriteString(sse("messages", `[{"id":"final","type":"ai","content":"最终答复","response_metadata":{"finish_reason":"stop"}},{}]`))
	input.WriteString(sse("", "[DONE]"))

	reply, err := readAssistantStream(strings.NewReader(input.String()), nil)
	if err != nil || reply != "最终答复" {
		t.Fatalf("reply length=%d err=%v", len(reply), err)
	}
}

func TestAssistantStreamAllowsLongAgentLoopBeforeFinalAnswer(t *testing.T) {
	var input strings.Builder
	for i := 0; i < 300; i++ {
		input.WriteString(sse("messages", `[{"id":"step-`+strconv.Itoa(i)+`","type":"AIMessageChunk","content":"internal"},{}]`))
	}
	input.WriteString(sse("messages", `[{"id":"final","type":"ai","content":"最终答复","response_metadata":{"finish_reason":"stop"}},{}]`))
	input.WriteString(sse("", "[DONE]"))

	reply, err := readAssistantStream(strings.NewReader(input.String()), nil)
	if err != nil || reply != "最终答复" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

func TestAssistantStreamFiltersInternalDataAndResetsMessage(t *testing.T) {
	input := sse("messages", `[{"id":"tool","type":"AIMessageChunk","content":"","tool_call_chunks":[{"args":"private"}]},{}]`) +
		sse("messages", `[{"id":"tool","type":"AIMessageChunk","content":"private args"},{}]`) +
		sse("messages|child", `[{"id":"child","type":"AIMessageChunk","content":"private subagent"},{}]`) +
		sse("messages", `[{"id":"hidden","type":"AIMessageChunk","content":"private hidden"},{"tags":["langsmith:hidden"]}]`) +
		sse("messages", `[{"id":"a","type":"AIMessageChunk","content":[{"type":"reasoning","text":"private thought"},{"type":"text","text":"正文"}]},{}]`) +
		sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"<tool_"},{}]`) +
		sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"calls>private</tool_calls>"},{}]`) +
		sse("values", `{"messages":[{"type":"tool","content":"private result"}]}`) +
		sse("messages", `[{"id":"b","type":"AIMessageChunk","content":"最终"},{}]`) +
		sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"late private"},{}]`) +
		sse("values", `{"messages":[{"id":"b","type":"ai","content":"最终答案"}]}`)
	var updates []string
	reply, err := readAssistantStream(strings.NewReader(input), func(text string) { updates = append(updates, text) })
	if err != nil || reply != "最终答案" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if strings.Contains(strings.Join(updates, "|"), "private") || strings.Contains(strings.Join(updates, "|"), "<tool_") {
		t.Fatalf("internal content leaked: %q", updates)
	}
	if !reflect.DeepEqual(updates, []string{"正文", "", "最终", "最终答案"}) {
		t.Fatalf("updates=%q", updates)
	}
}

func TestAssistantStreamValuesOnlyAndInterruptedPartial(t *testing.T) {
	for _, tt := range []struct {
		name, input, want string
		wantErr           bool
	}{
		{"values only", sse("values", `{"messages":[{"type":"ai","content":"answer"}]}`), "answer", false},
		{"upstream error", sse("messages", `[{"id":"a","type":"ai","content":"partial"},{}]`) + sse("error", `{"message":"private error"}`), "partial", true},
		{"truncated", sse("messages", `[{"id":"a","type":"ai","content":"partial"},{}]`), "partial", true},
		{"done", sse("messages", `[{"id":"a","type":"ai","content":"answer"},{}]`) + sse("", "[DONE]"), "answer", false},
		{"malformed", sse("messages", `[{"id":`), "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reply, err := readAssistantStream(strings.NewReader(tt.input), func(string) {})
			if reply != tt.want || (err != nil) != tt.wantErr {
				t.Fatalf("reply=%q err=%v", reply, err)
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("error leaked body")
			}
		})
	}
}

func TestAssistantStreamPublishesBeforeEOF(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	updates := make(chan string, 4)
	done := make(chan error, 1)
	go func() { _, err := readAssistantStream(r, func(text string) { updates <- text }); done <- err }()
	if _, err := io.WriteString(w, sse("messages", `[{"id":"a","type":"ai","content":"early"},{}]`)); err != nil {
		t.Fatal(err)
	}
	if got := receive(t, updates); got != "early" {
		t.Fatalf("got %q", got)
	}
	io.WriteString(w, sse("values", `{"messages":[{"id":"a","type":"ai","content":"early"}]}`))
	w.Close()
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestAssistantStreamHiddenMetadataSurvivesValuesSnapshot(t *testing.T) {
	input := sse("messages", `[{"id":"hidden","type":"AIMessageChunk","content":"private"},{"tags":["langsmith:hidden"]}]`) +
		sse("values", `{"messages":[{"id":"hidden","type":"ai","content":"private full"}]}`) +
		sse("values", `{"messages":[{"id":"answer","type":"ai","content":"public"}]}`)
	var updates []string
	reply, err := readAssistantStream(strings.NewReader(input), func(text string) { updates = append(updates, text) })
	if err != nil || reply != "public" || !reflect.DeepEqual(updates, []string{"public"}) {
		t.Fatalf("reply=%q updates=%q err=%v", reply, updates, err)
	}
}

func TestAssistantStreamDeduplicatesEventIDsNotRepeatedWords(t *testing.T) {
	frame := sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"哈"},{}]`)
	input := "id: one\n" + frame + "id: one\n" + frame + "id: two\n" + frame + sse("", "[DONE]")
	reply, err := readAssistantStream(strings.NewReader(input), func(string) {})
	if err != nil || reply != "哈哈" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

func TestAssistantStreamClearsInvalidatedDraftBeforeError(t *testing.T) {
	input := sse("messages", `[{"id":"a","type":"ai","content":"tentative"},{}]`) +
		sse("values", `{"messages":[{"id":"a","type":"ai","content":"tentative","tool_calls":[{"name":"platform.list"}]}]}`) + sse("error", `{}`)
	var updates []string
	reply, err := readAssistantStream(strings.NewReader(input), func(text string) { updates = append(updates, text) })
	if err == nil || reply != "" || !reflect.DeepEqual(updates, []string{"tentative", ""}) {
		t.Fatalf("reply=%q updates=%q err=%v", reply, updates, err)
	}
}

func TestAssistantStreamSkipsOversizedMultilineEventAndContinues(t *testing.T) {
	// 超过传输上限的事件整个丢弃，但流不能断：后面的 values 快照照常解析出答案。
	defer func(v int) { sseTransportLineLimit = v }(sseTransportLineLimit)
	sseTransportLineLimit = 8 << 10
	huge := "event: values\n" + strings.Repeat("data: "+strings.Repeat("x", 1024)+"\n", 9) + "\n"
	input := huge + sse("values", `{"messages":[{"id":"a","type":"ai","content":"哈哈"}]}`) + sse("", "[DONE]")
	var events []string
	reply, err := readAssistantStreamEvents(strings.NewReader(input), func(string) {}, func(k string) { events = append(events, k) })
	if err != nil || reply != "哈哈" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if !reflect.DeepEqual(events, []string{"oversized", "values", "done"}) {
		t.Fatalf("events=%v", events)
	}
}

func TestAssistantStreamSkipsOversizedSingleLineAndContinues(t *testing.T) {
	// 单行超长（bufio.Scanner 会直接 ErrTooLong 的情况）同样只丢该事件。
	defer func(v int) { sseTransportLineLimit = v }(sseTransportLineLimit)
	sseTransportLineLimit = 8 << 10
	input := sse("values", `{"messages":[{"id":"h","type":"human","content":"`+strings.Repeat("y", 20<<10)+`"}]}`) +
		sse("values", `{"messages":[{"id":"a","type":"ai","content":"哈哈"}]}`) + sse("", "[DONE]")
	reply, err := readAssistantStream(strings.NewReader(input), func(string) {})
	if err != nil || reply != "哈哈" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

func TestAssistantStreamAcceptsValuesLineAboveOldTwoMiBCap(t *testing.T) {
	// 2026-09-23 Lark 真实故障：limen 把 view_media 看过的图整张 base64 注入 human 消息，
	// 之后每个 values 快照都带着它。1 MB 的原图注入后一行 3.6 MB，旧读取器 2 MiB 上限直接 ErrTooLong。
	image := strings.Repeat("iVBORw0KGgo", 300<<10) // ≈3.3 MiB，比旧上限 maxSSELineBytes 大
	if len(image) <= maxSSELineBytes {
		t.Fatal("test image must exceed the old cap")
	}
	injected := `{"id":"h2","type":"human","content":[{"type":"text","text":"Here are the images you've viewed:"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + image + `"}}]}`
	input := sse("values", `{"messages":[{"id":"h1","type":"human","content":"这张图里几条待办？"},`+injected+`,{"id":"a","type":"ai","content":"图片里有 11 条待办"}]}`) + sse("", "[DONE]")
	reply, snapshot, err := readAssistantStreamSnapshots(strings.NewReader(input), nil, nil)
	if err != nil || reply != "图片里有 11 条待办" || len(snapshot) != 3 {
		t.Fatalf("reply=%q snapshot=%d err=%v", reply, len(snapshot), err)
	}
}

func TestAssistantStreamEmptyStateInvalidatesDraft(t *testing.T) {
	input := sse("messages", `[{"id":"a","type":"ai","content":"draft"},{}]`) + sse("values", `{"messages":[]}`)
	var updates []string
	reply, err := readAssistantStream(strings.NewReader(input), func(text string) { updates = append(updates, text) })
	if err != nil || reply != "" || !reflect.DeepEqual(updates, []string{"draft", ""}) {
		t.Fatalf("reply=%q updates=%q err=%v", reply, updates, err)
	}
}

func TestAssistantStreamDoesNotExposeReasoningBeforeSplitToolTag(t *testing.T) {
	input := sse("messages", `[{"id":"a","type":"ai","content":"<think>private</think><tool_"},{}]`) + sse("", "[DONE]")
	reply, err := readAssistantStream(strings.NewReader(input), func(text string) {
		if strings.Contains(text, "private") {
			t.Error("reasoning leaked")
		}
	})
	if err != nil || reply != "" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}
