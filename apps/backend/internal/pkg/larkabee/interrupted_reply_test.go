package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

const upstreamInterruptedReply = `Your task was interrupted — the system is busy. Reply "Continue" to resume from where it stopped.`

// 本轮停在真实确认票时，兜底文案不能替代操作摘要。
func TestInterruptedReplyRendersPendingSummary(t *testing.T) {
	stub := &limenStub{turns: [][]map[string]any{append(confirmMessages(t), aiText(upstreamInterruptedReply))}}
	server := stub.serve()
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.Ask(context.Background(), AskInput{Prompt: "建需求", UserID: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(reply, upstreamInterruptedReply) || !strings.Contains(reply, "标题：Lark 渠道联调验证") || !strings.Contains(reply, "回复「确认」") {
		t.Fatalf("必须显示真实待确认摘要：%q", reply)
	}
	if len(stub.prompts) != 1 {
		t.Fatal("待确认时不应追加模型调用")
	}
}

// 直接检查 Lark 最终卡片，写入结果只来自审计依赖，不能把模型中断伪装成完整成功。
func TestInterruptedReplyFinalLarkCard(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reply     string
		writes    []TurnWrite
		lookupErr error
		want      string
	}{
		{name: "未执行", reply: upstreamInterruptedReply, want: "未完成"},
		{name: "已有成功写入", reply: upstreamInterruptedReply, writes: []TurnWrite{{Number: "REQ-9585", Title: "节点角色", URL: "/project-space/requirements/r1"}}, want: "已核实"},
		{name: "审计不可用", reply: upstreamInterruptedReply, lookupErr: fmt.Errorf("audit unavailable"), want: "未完成"},
		{name: "确认补偿仍失败", reply: upstreamInterruptedReply + approvalNotExecutedNotice, want: "未完成"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := newFakeChannel()
			worker := NewWorker(ch, NewService(&stubAsker{reply: tc.reply}, ServiceConfig{}), nil).
				WithTurnWrites(&stubTurnWrites{writes: tc.writes, err: tc.lookupErr}, "https://codrive.example")
			if err := ch.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", UserID: "u", ChatType: "group", Content: "查询"}); err != nil {
				t.Fatal(err)
			}
			worker.jobs.Wait()
			card := receive(t, receive(t, ch.streams).updates)
			if strings.Contains(card, upstreamInterruptedReply) || !strings.Contains(card, tc.want) {
				t.Fatalf("错误的最终卡片：%s", card)
			}
			if len(tc.writes) > 0 && (!strings.Contains(card, "REQ-9585") || !strings.Contains(card, "未完成")) {
				t.Fatalf("必须保留成功记录及未完成说明：%s", card)
			}
			if tc.lookupErr != nil && strings.Contains(card, "已核实") {
				t.Fatal("审计失败不能声称已核实写入")
			}
			if strings.HasSuffix(tc.reply, approvalNotExecutedNotice) && !strings.Contains(card, "仍然没有执行成功") {
				t.Fatal("不能丢失未执行提示")
			}
		})
	}
}

// 上一轮失败、本轮正常时，历史消息和同一轮被替换的草稿都不得粘在新答复前面。
func TestInterruptedReplyThenHealthyAnswerReplacesHistory(t *testing.T) {
	old := map[string]any{"type": "ai", "id": "old", "content": upstreamInterruptedReply}
	human := map[string]any{"type": "human", "id": "human", "content": "新问题"}
	answer := map[string]any{"type": "ai", "id": "new", "content": "新的正常答复"}
	var stream strings.Builder
	for _, messages := range [][]map[string]any{{old, human}, {old, human, aiText(upstreamInterruptedReply)}, {old, human, answer}} {
		data, _ := json.Marshal(map[string]any{"messages": messages})
		fmt.Fprintf(&stream, "event: values\ndata: %s\n\n", data)
	}
	stream.WriteString("data: [DONE]\n\n")
	var displayed string
	reply, _, err := readAssistantStreamSnapshots(strings.NewReader(stream.String()), func(text string) { displayed = text }, nil)
	if err != nil || reply != "新的正常答复" || displayed != reply {
		t.Fatalf("旧文案未被替换：reply=%q displayed=%q err=%v", reply, displayed, err)
	}
}

func TestInterruptedReplyStreamingCardIsReplacedByHealthyAnswer(t *testing.T) {
	ch := newFakeChannel()
	finish := make(chan struct{})
	worker := NewWorker(ch, NewService(streamingAskFunc(func(ctx context.Context, _ AskInput, publish func(string)) (string, error) {
		publish(upstreamInterruptedReply)
		select {
		case <-finish:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		publish("新的正常答复")
		return "新的正常答复", nil
	}), ServiceConfig{}), nil)
	worker.loadingInterval = 10 * time.Millisecond
	if err := ch.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", UserID: "u", ChatType: "group", Content: "查询"}); err != nil {
		t.Fatal(err)
	}
	stream := receive(t, ch.streams)
	draft := receive(t, stream.updates)
	close(finish)
	worker.jobs.Wait()
	if strings.Contains(draft, "Your task was interrupted") || !strings.Contains(draft, "未完成") {
		t.Fatalf("中间卡片仍透出英文兜底：%s", draft)
	}
	final := receive(t, stream.updates)
	for len(stream.updates) > 0 {
		final = receive(t, stream.updates)
	}
	if !strings.Contains(final, "新的正常答复") || strings.Contains(final, "未完成") || strings.Contains(final, "Your task was interrupted") {
		t.Fatalf("正常终态没有替换旧提示：%s", final)
	}
}

func TestInterruptedReplyDoesNotStripQuotedOrOrdinaryContent(t *testing.T) {
	for _, reply := range []string{"正常答复", "你看到的提示是：" + upstreamInterruptedReply, upstreamInterruptedReply + "\n这是错误文案的说明"} {
		if got := renderLarkInterruptedReply(reply, ""); got != reply {
			t.Fatalf("不得改写正常正文：got=%q want=%q", got, reply)
		}
	}
	cn := "任务中途中断了，系统有点忙。回复「继续」即可接着刚才的进度往下做。"
	if got := renderLarkInterruptedReply(cn, ""); !strings.Contains(got, "未完成") {
		t.Fatalf("中文兜底应走相同分支：%q", got)
	}
}
