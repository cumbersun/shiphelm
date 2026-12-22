package larkabee

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 模型自己编一张确认卡、却没真的调用写工具——Lark 里卡片只是文本，用户分不出真假，
// 回「确认」后台却没有票，这笔写入就无声地丢了。2026-09-22 test 实测（BUG-2947）。
func askOnce(t *testing.T, assistantText string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			fmt.Fprint(w, `{"thread_id":"thread-1"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: values\ndata: {\"messages\":[{\"type\":\"human\",\"content\":\"q\"},{\"type\":\"ai\",\"content\":%q}]}\n\n", assistantText)
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.Ask(context.Background(), AskInput{ConversationID: "chat/user", UserID: "u", Prompt: "q"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return reply
}

func TestFabricatedConfirmationCardIsCalledOut(t *testing.T) {
	reply := askOnce(t, "待确认操作（回复「确认」执行，其他内容放弃）：\n更新 Bug 严重程度\n回复「确认」我就执行；回复「取消」则不执行。")
	if !strings.Contains(reply, "并没有真正发起这笔写操作") {
		t.Fatalf("没有确认票却摆出确认卡，必须当场拆穿，实际回复：%q", reply)
	}
}

func TestOrdinaryReplyIsNotTouched(t *testing.T) {
	reply := askOnce(t, "REQ-3546 当前停在「需求质量审查（待开始）」。")
	if strings.Contains(reply, "并没有真正发起这笔写操作") {
		t.Fatalf("普通回答不得被加提示：%q", reply)
	}
}

func TestConfirmationPhrasingVariantsAreRecognised(t *testing.T) {
	for _, s := range []string{`回复「确认」我就执行`, `回复"确认"即可`, `回复 确认 执行`, `回复『确认』`} {
		if !looksLikeConfirmationCard(s) {
			t.Fatalf("应识别为确认话术：%q", s)
		}
	}
	for _, s := range []string{"已完成，标签已添加。", "这条需求当前在评审阶段。", "确认一下：你说的是 REQ-3546 吗？"} {
		if looksLikeConfirmationCard(s) {
			t.Fatalf("不应误判成确认话术：%q", s)
		}
	}
}
